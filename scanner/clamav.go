package scanner

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultClamAVAddress   = "unix:///run/clamav/clamd.ctl"
	clamChunkSize          = 64 * 1024
	defaultMaxClamStreamMB = 25
)

var errClamStreamLimit = errors.New("file exceeds clamd stream size limit")

type ClamAV struct {
	network        string
	address        string
	timeout        time.Duration
	maxStreamBytes int64
	dial           func(ctx context.Context) (net.Conn, error)
}

func NewClamAV(endpoint string) *ClamAV {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		endpoint = defaultClamAVAddress
	}

	network := "tcp"
	address := endpoint
	switch {
	case strings.HasPrefix(endpoint, "unix://"):
		network = "unix"
		address = strings.TrimPrefix(endpoint, "unix://")
	case strings.HasPrefix(endpoint, "tcp://"):
		network = "tcp"
		address = strings.TrimPrefix(endpoint, "tcp://")
	case strings.HasPrefix(endpoint, "/"):
		network = "unix"
		address = endpoint
	}

	return &ClamAV{
		network:        network,
		address:        address,
		timeout:        5 * time.Minute,
		maxStreamBytes: defaultMaxClamStreamMB * 1024 * 1024,
		dial: func(ctx context.Context) (net.Conn, error) {
			dialer := net.Dialer{Timeout: 10 * time.Second}
			return dialer.DialContext(ctx, network, address)
		},
	}
}

func (c *ClamAV) Name() string {
	return "clamav"
}

func (c *ClamAV) Scan(ctx context.Context, absPath string) (Result, error) {
	info, err := os.Stat(absPath)
	if err != nil {
		return Result{Status: StatusFailed, Engine: c.Name()}, fmt.Errorf("clamav stat: %w", err)
	}

	var files []string
	if !info.IsDir() {
		files = []string{absPath}
	} else {
		err = filepath.WalkDir(absPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			files = append(files, p)
			return nil
		})
		if err != nil {
			return Result{Status: StatusFailed, Engine: c.Name()}, fmt.Errorf("clamav walk: %w", err)
		}
	}

	var threats []string
	var scannedCount int
	var skippedLarge int
	for _, filePath := range files {
		if err := ctx.Err(); err != nil {
			return Result{Status: StatusFailed, Engine: c.Name()}, err
		}

		if c.maxStreamBytes > 0 {
			if st, statErr := os.Stat(filePath); statErr == nil && st.Size() > c.maxStreamBytes {
				skippedLarge++
				continue
			}
		}

		threat, err := c.scanFile(ctx, filePath)
		if errors.Is(err, errClamStreamLimit) {
			skippedLarge++
			continue
		}
		if err != nil {
			return Result{Status: StatusFailed, Engine: c.Name(), Summary: err.Error()}, err
		}
		scannedCount++
		if threat != "" {
			threats = append(threats, fmt.Sprintf("%s: %s", filepath.Base(filePath), threat))
		}
	}

	if len(threats) > 0 {
		return Result{
			Status:  StatusInfected,
			Engine:  c.Name(),
			Summary: fmt.Sprintf("Detected %d threat(s): %s", len(threats), strings.Join(threats, "; ")),
			Threats: threats,
		}, nil
	}

	if scannedCount == 0 && skippedLarge > 0 {
		return Result{
			Status:  StatusSkipped,
			Engine:  c.Name(),
			Summary: fmt.Sprintf("Skipped %d large file(s) exceeding ClamAV %d MB stream limit.", skippedLarge, c.maxStreamBytes/(1024*1024)),
		}, nil
	}

	summary := fmt.Sprintf("Scanned %d file(s) with ClamAV; no threats found.", scannedCount)
	if skippedLarge > 0 {
		summary = fmt.Sprintf("Scanned %d file(s) with ClamAV (%d large file(s) over %d MB skipped); no threats found.", scannedCount, skippedLarge, c.maxStreamBytes/(1024*1024))
	}

	return Result{
		Status:  StatusClean,
		Engine:  c.Name(),
		Summary: summary,
	}, nil
}

func (c *ClamAV) scanFile(ctx context.Context, absFile string) (string, error) {
	f, err := os.Open(absFile)
	if err != nil {
		return "", fmt.Errorf("open file for scan: %w", err)
	}
	defer f.Close()

	conn, err := c.dial(ctx)
	if err != nil {
		return "", fmt.Errorf("connect to clamd (%s %s): %w", c.network, c.address, err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(c.timeout))
	}

	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return "", fmt.Errorf("write clamd command: %w", err)
	}

	buf := make([]byte, clamChunkSize)
	var lenBuf [4]byte

	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(lenBuf[:], uint32(n))
			if _, err := conn.Write(lenBuf[:]); err != nil {
				return "", fmt.Errorf("write clamd chunk size: %w", err)
			}
			if _, err := conn.Write(buf[:n]); err != nil {
				if reply, readReplyErr := bufio.NewReader(conn).ReadString('\x00'); readReplyErr == nil && strings.Contains(strings.ToLower(reply), "size limit exceeded") {
					return "", errClamStreamLimit
				}
				return "", fmt.Errorf("write clamd chunk: %w", err)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("read file for scan: %w", readErr)
		}
	}

	// Zero-length chunk signals end of stream...
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return "", fmt.Errorf("finalize clamd stream: %w", err)
	}

	reply, err := bufio.NewReader(conn).ReadString('\x00')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read clamd reply: %w", err)
	}

	reply = strings.TrimSpace(strings.TrimSuffix(reply, "\x00"))
	switch {
	case strings.HasSuffix(reply, "OK"):
		return "", nil
	case strings.HasSuffix(reply, "FOUND"):
		trimmed := strings.TrimPrefix(reply, "stream:")
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "FOUND")
		return strings.TrimSpace(trimmed), nil
	case strings.Contains(strings.ToLower(reply), "size limit exceeded"):
		return "", errClamStreamLimit
	default:
		return "", fmt.Errorf("unexpected clamd response: %q", reply)
	}
}
