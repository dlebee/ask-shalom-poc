package kevaso

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
	"kevaso.com/core/api/client"
)

// kvoConfig is the part of a kvo config file Ask Shalom reads (Kevaso's own loader is internal).
type kvoConfig struct {
	CurrentContext string                `yaml:"current-context"`
	Contexts       map[string]kvoContext `yaml:"contexts"`
}

type kvoContext struct {
	Server      string `yaml:"server"`
	CA          string `yaml:"ca"`
	Certificate string `yaml:"certificate"`
	Key         string `yaml:"key"`
	Login       bool   `yaml:"login"`
	// Proxy is a program on this computer that signs in to the cluster itself (credential-vault).
	Proxy *struct {
		Socket  string `yaml:"socket"`
		Cluster string `yaml:"cluster"`
	} `yaml:"proxy"`
}

// ClientFromConfig builds a Kevaso API client from a kvo config file and a context in it ("" =
// its current context). Certificate contexts work as they are. A login context (kvo login) works
// only with a token in $KVO_TOKEN: kvo's token store is internal to Kevaso (NOTES-kevaso.md).
func ClientFromConfig(path, ctxName string) (*client.Client, error) {
	if path == "" {
		return nil, fmt.Errorf("no kvo config given")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg kvoConfig
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if ctxName == "" {
		ctxName = cfg.CurrentContext
	}
	kc, ok := cfg.Contexts[ctxName]
	if !ok {
		return nil, fmt.Errorf("%s: no context %q", path, ctxName)
	}
	if p := kc.Proxy; p != nil {
		if p.Cluster == "" || !filepath.IsAbs(p.Socket) || kc.Server != "" || kc.CA != "" || kc.Certificate != "" || kc.Key != "" || kc.Login {
			return nil, fmt.Errorf("%s: context %q needs its proxy's socket (a full path) and cluster, and nothing else", path, ctxName)
		}
		return client.NewProxied(p.Socket, p.Cluster), nil
	}
	ca, err := os.ReadFile(kc.CA)
	if err != nil {
		return nil, err
	}
	servers := client.SplitServers(kc.Server)
	var cert, key []byte
	if kc.Certificate != "" && !kc.Login {
		if cert, err = os.ReadFile(kc.Certificate); err != nil {
			return nil, err
		}
		if key, err = os.ReadFile(kc.Key); err != nil {
			return nil, err
		}
	}
	c, err := client.NewTLSEndpoints(servers, ca, cert, key)
	if err != nil {
		return nil, err
	}
	if cert == nil {
		tok := strings.TrimSpace(os.Getenv("KVO_TOKEN"))
		if tok == "" {
			return nil, fmt.Errorf("context %q signs in with kvo login; Ask Shalom can't read kvo's token store yet: set KVO_TOKEN", ctxName)
		}
		c.Token = func(context.Context) (string, error) { return tok, nil }
	}
	return c, nil
}
