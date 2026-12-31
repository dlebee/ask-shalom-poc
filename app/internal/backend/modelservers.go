package backend

import (
	"context"
	"errors"
	"time"

	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
)

// ModelServers are the servers with open models that OpenCode's sessions can use. Their keys don't come here.
func (b *Backend) ModelServers() ([]openmodels.Server, error) {
	if b.w.Servers == nil {
		return []openmodels.Server{}, nil
	}
	return b.w.Servers.List()
}

// AddModelServer keeps a server that answers with its models. The key goes to the Mac's keychain.
func (b *Backend) AddModelServer(name, address, key string) (openmodels.Server, error) {
	if b.w.Servers == nil {
		return openmodels.Server{}, errors.New("there is nowhere to keep it")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return b.w.Servers.Add(ctx, name, address, key)
}

func (b *Backend) RemoveModelServer(url string) error {
	if b.w.Servers == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return b.w.Servers.Remove(ctx, url)
}
