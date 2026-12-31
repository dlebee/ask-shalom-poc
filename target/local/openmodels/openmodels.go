// Package openmodels is the servers with open models that the owner added: an Ollama, vLLM, LM Studio or llama.cpp elsewhere, or a
// service such as Hugging Face's, anything that speaks OpenAI's protocol. Their addresses are in a file, their keys in the
// Mac's keychain.
package openmodels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

type Server struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Models []string `json:"models"` // when it was last asked
}

var notInID = regexp.MustCompile(`[^a-z0-9]+`)

// ID is how a program calls it.
func (s Server) ID() string {
	return "at-" + strings.Trim(notInID.ReplaceAllString(strings.ToLower(s.Name), "-"), "-")
}

// Keys keeps the keys, by the server's address.
type Keys interface {
	Get(ctx context.Context, url string) (string, error) // "" when there is none
	Set(ctx context.Context, url, key string) error      // "" takes it away
}

type Servers struct {
	File string
	Keys Keys
	mu   sync.Mutex
}

// Here are the owner's own.
func Here() *Servers {
	home, _ := os.UserHomeDir()
	return &Servers{File: filepath.Join(home, ".shalom", "opencode", "servers.json"), Keys: Keychain{}}
}

func (s *Servers) List() ([]Server, error) {
	out := []Server{}
	b, err := os.ReadFile(s.File)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

func (s *Servers) Key(ctx context.Context, url string) (string, error) { return s.Keys.Get(ctx, url) }

// Version changes with the servers.
func (s *Servers) Version() string {
	i, err := os.Stat(s.File)
	if err != nil {
		return ""
	}
	return i.ModTime().String()
}

// Add asks the server for its models, and keeps it if it answers. One with the same address is replaced.
func (s *Servers) Add(ctx context.Context, name, address, key string) (Server, error) {
	at, err := Address(address, key != "")
	if err != nil {
		return Server{}, err
	}
	n := Server{Name: strings.Join(strings.Fields(name), " "), URL: at}
	if n.Name == "" {
		u, _ := url.Parse(at)
		n.Name = u.Hostname()
	}
	if n.ID() == "at-" {
		return n, errors.New("give it a name with letters or digits")
	}
	if n.Models, err = Ask(ctx, at, key); err != nil {
		return n, err
	}
	if len(n.Models) == 0 {
		return n, errors.New("it answers, but it has no models yet")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.List()
	if err != nil {
		return n, err
	}
	all = slices.DeleteFunc(all, func(x Server) bool { return x.URL == at })
	if slices.ContainsFunc(all, func(x Server) bool { return x.ID() == n.ID() }) {
		return n, fmt.Errorf("there is another one called %s", n.Name)
	}
	if err := s.Keys.Set(ctx, at, key); err != nil {
		return n, err
	}
	return n, here.Keep(s.File, append(all, n))
}

func (s *Servers) Remove(ctx context.Context, url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.List()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(all, func(x Server) bool { return x.URL == url }) {
		return nil
	}
	if err := s.Keys.Set(ctx, url, ""); err != nil {
		return err
	}
	return here.Keep(s.File, slices.DeleteFunc(all, func(x Server) bool { return x.URL == url }))
}

// Address is what the user typed as the base of the API. A key only goes over https, or stays on this Mac.
func Address(typed string, key bool) (string, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", errors.New("give its address")
	}
	if !strings.Contains(typed, "://") {
		if key {
			typed = "https://" + typed
		} else {
			typed = "http://" + typed
		}
	}
	u, err := url.Parse(typed)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("that isn't an address such as https://models.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("put the key in its own field, not in the address")
	}
	if ip := net.ParseIP(u.Hostname()); key && u.Scheme == "http" && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("with a key it has to be https: over http others could read the key")
	}
	if u.Path = strings.TrimRight(u.Path, "/"); u.Path == "" {
		u.Path = "/v1"
	}
	return u.String(), nil
}

var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Ask has the server say which models it has.
func Ask(ctx context.Context, base, key string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := client.Do(req)
	if err != nil {
		var e *url.Error
		if errors.As(err, &e) {
			err = e.Err
		}
		return nil, fmt.Errorf("it doesn't answer: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		if key == "" {
			return nil, errors.New("it wants a key")
		}
		return nil, errors.New("it doesn't take that key")
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("it answers %s: is that its address?", res.Status)
	}
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&v); err != nil {
		return nil, errors.New("what answers there isn't a model server")
	}
	out := []string{}
	for _, m := range v.Data {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	slices.Sort(out)
	return out, nil
}

// Keychain is the Mac's own, through its command.
type Keychain struct{}

const service = "Ask Shalom model server"

func (Keychain) Get(ctx context.Context, at string) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", service, "-a", at, "-w").Output()
	var e *exec.ExitError
	if errors.As(err, &e) && e.ExitCode() == 44 { // there is none
		return "", nil
	}
	if err != nil {
		return "", errors.New("the keychain doesn't give it")
	}
	return strings.TrimSpace(string(out)), nil
}

var plain = regexp.MustCompile(`^[!-~]+$`)

// Set gives the key on the command's input: others on this Mac could see its arguments.
func (Keychain) Set(ctx context.Context, at, key string) error {
	if key == "" {
		err := exec.CommandContext(ctx, "/usr/bin/security", "delete-generic-password", "-s", service, "-a", at).Run()
		var e *exec.ExitError
		if errors.As(err, &e) && e.ExitCode() == 44 {
			return nil
		}
		return err
	}
	if !plain.MatchString(key) || strings.ContainsAny(key, `"'\`) || strings.ContainsAny(at, `"'\ `) {
		return errors.New("that doesn't look like a key: it has spaces or quotes in it")
	}
	c := exec.CommandContext(ctx, "/usr/bin/security", "-i")
	c.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s \"%s\" -a \"%s\" -w \"%s\"\n", service, at, key))
	var said bytes.Buffer
	c.Stderr = &said
	if err := c.Run(); err != nil || said.Len() > 0 { // it ends well even when that failed
		return errors.New("the keychain didn't take the key")
	}
	return nil
}
