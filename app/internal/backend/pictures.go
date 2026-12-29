package backend

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/dlebee/ask-shalom-poc/target"
)

const maxPicture = 8 << 20

var pictures = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}

// AddPicture saves a picture the user pasted (base64) where the sessions of an agent can open it, and says where
// that is. The message sent after it names it.
func (b *Backend) AddPicture(p PaneRef, data string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", errors.New("that isn't a picture")
	}
	kind := pictures[http.DetectContentType(raw)]
	if kind == "" {
		return "", errors.New("only PNG, JPEG, GIF and WebP pictures can be sent")
	}
	if len(raw) > maxPicture {
		return "", errors.New("that picture is too big to send")
	}
	ref, ok := b.ref(p.Target)
	if !ok {
		return "", errors.New("no such target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return "", err
	}
	w, ok := t.(target.Writer)
	if !ok {
		return "", errors.New("pictures can't be sent there")
	}
	var id [4]byte
	_, _ = rand.Read(id[:])
	name := time.Now().Format("20060102-150405-") + hex.EncodeToString(id[:]) + "." + kind
	return w.WritePicture(ctx, target.AgentRef{Namespace: p.Namespace, Name: p.Agent}, name, raw)
}
