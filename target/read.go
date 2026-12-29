package target

import (
	"context"
	"errors"
	"strconv"
)

var (
	ErrNoFile  = errors.New("the agent doesn't have that file any more")
	ErrTooBig  = errors.New("the file is too big to open here")
	ErrNoAgent = errors.New("the agent isn't running")
)

// readScript prints one file. Paths are the agent's own: absolute, under ~, or in its work folder.
const readScript = `cd "$HOME/work" 2>/dev/null || cd /root/work || exit 44
f=$1; case "$f" in "~/"*) f="$HOME/${f#"~/"}";; -*) f="./$f";; esac
[ -f "$f" ] || exit 44
[ "$(wc -c < "$f")" -le "$2" ] || exit 45
exec cat "$f"`

// ReadCommand is the command a platform runs in the agent for ReadFile, and ReadError what its exit
// code means.
func ReadCommand(path string, limit int) []string {
	return []string{"sh", "-c", readScript, "sh", path, strconv.Itoa(limit)}
}

func ReadError(code int) error {
	switch code {
	case 0:
		return nil
	case 44:
		return ErrNoFile
	case 45:
		return ErrTooBig
	}
	return errors.New("reading the file failed (exit " + strconv.Itoa(code) + ")")
}

// Here is a SessionClient whose sessions work on this computer. ReadHere reads a file one of them mentions,
// relative to the folder it works in, and says where it is.
type Here interface {
	ReadHere(ctx context.Context, session, path string, limit int) (at string, data []byte, err error)
}
