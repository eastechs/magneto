package vault

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

type guardedWriter struct {
	file    *os.File
	reserve int64
}

func (v *Vault) Writer(f *os.File) io.Writer {
	if v.MinFreeBytes <= 0 {
		return f
	}
	return guardedWriter{f, v.MinFreeBytes}
}

func (w guardedWriter) Write(p []byte) (int, error) {
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(w.file.Fd()), &stat); err != nil {
		return 0, err
	}
	if int64(stat.Bavail)*int64(stat.Bsize)-int64(len(p)) < w.reserve {
		return 0, ErrLowDiskSpace
	}
	return w.file.Write(p)
}
