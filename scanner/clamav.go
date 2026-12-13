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
	defaultClamAVAddress     = "unix:///run/clamav/clamd.ctl"
	clamChunkSize            = 64 * 1024
	DefaultClamAVMaxStreamMB = 25
)

var errClamStreamLimit = errors.New("ClamAV scan limit exceeded")

func (cfg Config) clamAV() *ClamAV {
	c := NewClamAV(cfg.ClamAVAddress)
	if cfg.ClamAVTimeout > 0 {
		c.timeout = cfg.ClamAVTimeout
	}
	if cfg.ClamAVMaxStreamMB > 0 {
		c.maxStreamBytes = int64(cfg.ClamAVMaxStreamMB) << 20
	}
	return c
}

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
		maxStreamBytes: DefaultClamAVMaxStreamMB * 1024 * 1024,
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

	var coverage clamCoverage
	for _, filePath := range files {
		threat, err := c.scanFile(ctx, filePath, &coverage)
		if err != nil {
			return Result{Status: StatusFailed, Engine: c.Name(), Summary: err.Error()}, err
		}
		if threat != "" {
			detail := fmt.Sprintf("%s: %s", filepath.Base(filePath), threat)
			return Result{Status: StatusInfected, Engine: c.Name(), Summary: detail, Threats: []string{detail}}, nil
		}
	}

	status := StatusClean
	summary := fmt.Sprintf("ClamAV scanned %d file(s), %d bytes. No threats detected.", len(files), coverage.bytes)
	if coverage.largeSections > 0 {
		status = StatusSegmented
		summary = fmt.Sprintf("ClamAV checked %d bytes using %d overlapping sections for large files. No threats detected. Whole-file analysis was unavailable.", coverage.bytes, coverage.largeSections)
	}
	if coverage.limited > 0 {
		status = StatusSkipped
		if coverage.finished > 0 {
			status = StatusPartial
		}
		summary = fmt.Sprintf("ClamAV reached a scan limit in %d of %d sections. It checked %d of %d bytes. Treat these files as unverified.", coverage.limited, coverage.finished+coverage.limited, coverage.bytes, coverage.total)
	}
	return Result{
		Status:  status,
		Engine:  c.Name(),
		Summary: summary,
	}, nil
}

type clamCoverage struct {
	bytes, total                     int64
	finished, limited, largeSections int
}

func (c *ClamAV) scanFile(ctx context.Context, absFile string, coverage *clamCoverage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.Open(absFile)
	if err != nil {
		return "", fmt.Errorf("open file for scan: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || c.maxStreamBytes <= 0 {
		return "", errors.New("invalid file or stream size for scanning")
	}

	// Overlap catches short signatures across boundaries. Each stream still lacks
	// full container context, even when every byte is covered.
	coverage.total += info.Size()
	window := c.maxStreamBytes
	large := info.Size() > window
	var start, checkedEnd int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		size := min(window, info.Size()-start)
		end := start + size
		threat, err := c.scanStream(ctx, io.NewSectionReader(f, start, size), size)
		switch {
		case errors.Is(err, errClamStreamLimit):
			// Expanded contents can hit the daemon budget even within a valid
			// stream. Retry once at half size, only for already segmented files.
			if large && window == c.maxStreamBytes && size > 1 {
				window = size / 2
				continue
			}
			coverage.limited++
		case err != nil || threat != "":
			return threat, err
		default:
			coverage.finished++
			coverage.bytes += max(0, end-max(start, checkedEnd))
			checkedEnd = max(checkedEnd, end)
		}
		if large {
			coverage.largeSections++
		}
		if end == info.Size() {
			break
		}
		start = end - min(int64(clamChunkSize), window/4)
	}

	current, err := os.Stat(absFile)
	if err != nil || !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
		return "", errors.New("file changed while scanning")
	}
	return "", nil
}

func (c *ClamAV) scanStream(ctx context.Context, f io.Reader, size int64) (string, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return "", fmt.Errorf("connect to clamd (%s %s): %w", c.network, c.address, err)
	}
	defer conn.Close()

	deadline := time.Now().Add(c.timeout)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return "", fmt.Errorf("write clamd command: %w", err)
	}

	buf := make([]byte, clamChunkSize)
	var lenBuf [4]byte
	var sent int64

	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			if sent+int64(n) > c.maxStreamBytes {
				return "", errClamStreamLimit
			}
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
			sent += int64(n)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("read file for scan: %w", readErr)
		}
	}

	if sent != size {
		return "", errors.New("file size changed while scanning")
	}

	// Zero-length chunk signals end of stream...
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return "", fmt.Errorf("finalize clamd stream: %w", err)
	}

	reply, err := bufio.NewReader(conn).ReadString('\x00')
	if err != nil {
		return "", fmt.Errorf("read clamd reply: %w", err)
	}

	reply = strings.TrimSpace(strings.TrimSuffix(reply, "\x00"))
	switch {
	case reply == "stream: OK":
		return "", nil
	case strings.HasPrefix(reply, "stream: Heuristics.Limits.Exceeded"):
		return "", errClamStreamLimit
	case strings.HasPrefix(reply, "stream: ") && strings.HasSuffix(reply, " FOUND"):
		trimmed := strings.TrimPrefix(reply, "stream:")
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "FOUND")
		if strings.TrimSpace(trimmed) == "" {
			return "", errors.New("missing clamd detection name")
		}
		return strings.TrimSpace(trimmed), nil
	case strings.Contains(strings.ToLower(reply), "size limit exceeded"):
		return "", errClamStreamLimit
	default:
		return "", fmt.Errorf("unexpected clamd response: %q", reply)
	}
}
