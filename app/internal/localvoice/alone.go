package localvoice

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// MicAlone is this Mac's microphone, open only while no other program holds the lock file: Ask Shalom's voice
// extension for Claude holds it while it listens, and both would answer to "Shalom".
func MicAlone(lock string) Source { return mic{lock: lock} }

var errOther = errors.New("Ask Shalom's voice extension in Claude is listening already. Stop it there first, or both would answer you")

// alone takes the lock until free is called. A lock that can't be made doesn't keep anybody from talking.
func alone(path string) (free func(), err error) {
	if path == "" || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return func() {}, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, nil
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errOther
		}
		return func() {}, nil
	}
	return func() { f.Close() }, nil
}
