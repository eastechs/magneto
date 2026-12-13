package vault

import (
	"crypto/sha256"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Version binds a grant or retention decision to a particular local file.
// ctime changes on writes even when a replacement preserves size and mtime.
func Version(file *os.File) (string, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &st); err != nil {
		return "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return "", ErrInvalidPath
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d:%d:%d:%d:%d", st.Dev, st.Ino, st.Size, st.Ctim.Sec, st.Ctim.Nsec))
	return fmt.Sprintf("%x", sum), nil
}

func FileVersion(path string) (string, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return Version(file)
}
