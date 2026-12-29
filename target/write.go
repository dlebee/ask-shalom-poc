package target

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Writer is a Target that can be given a picture for an agent's sessions to look at. It says where it put it.
type Writer interface {
	WritePicture(ctx context.Context, ref AgentRef, name string, data []byte) (path string, err error)
}

// writeScript reads just so many bytes, so it ends also where the end of the input isn't passed on.
const writeScript = `set -e
d="$HOME/.shalom-pictures"
mkdir -p "$d"
head -c "$2" > "$d/$1"
[ "$(wc -c < "$d/$1")" -eq "$2" ]
chmod 700 "$d"; chmod 600 "$d/$1"
chown "$(stat -c %u:%g "$HOME")" "$d" "$d/$1" 2>/dev/null || true
printf %s "$d/$1"`

// WriteCommand is the command a platform runs in the agent for WritePicture, with the picture as its input.
func WriteCommand(name string, size int) []string {
	return []string{"sh", "-c", writeScript, "sh", name, strconv.Itoa(size)}
}

// Written is what it said: where the picture is.
func Written(code int, out string) (string, error) {
	if out = strings.TrimSpace(out); code != 0 || !strings.HasPrefix(out, "/") {
		return "", errors.New("the picture couldn't be saved where the agent runs (exit " + strconv.Itoa(code) + ")")
	}
	return out, nil
}
