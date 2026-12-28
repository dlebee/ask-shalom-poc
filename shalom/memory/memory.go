// Package memory is Shalom's own conversation on this device: light, compacted, never a copy of
// agents' sessions. Only what the user said and what Shalom answered are kept; tool traffic and
// agent output stay with the agents and are fetched again when needed.
package memory

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// File keeps one device's conversation in a JSON-lines file.
type File struct {
	Path string
	// Keep is how many recent messages stay word for word; older ones fold into one summary.
	Keep int
	// SummaryLines caps the summary.
	SummaryLines int

	mu   sync.Mutex
	msgs []shalom.Message
}

// DeviceID names this device's memory: the host name, unless ASK_SHALOM_DEVICE is set.
func DeviceID() string {
	if d := os.Getenv("ASK_SHALOM_DEVICE"); d != "" {
		return d
	}
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "default"
	}
	return strings.ReplaceAll(h, string(filepath.Separator), "_")
}

// Open loads dir/<device>.jsonl.
func Open(dir, device string) (*File, error) {
	f := &File{Path: filepath.Join(dir, device+".jsonl"), Keep: 12, SummaryLines: 12}
	r, err := os.Open(f.Path)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m shalom.Message
		if json.Unmarshal(sc.Bytes(), &m) == nil {
			f.msgs = append(f.msgs, m)
		}
	}
	return f, sc.Err()
}

// InMemory is a memory that is never written (tests, one-shot runs).
func InMemory() *File { return &File{Keep: 12, SummaryLines: 12} }

func (f *File) Append(m shalom.Message) error {
	if m.Role != "user" && m.Role != "assistant" {
		return nil // tool traffic is never kept
	}
	if m.Role == "assistant" && m.Content == "" {
		return nil
	}
	m.ToolCalls, m.ToolCallID = nil, ""
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, m)
	if len(f.msgs) > 2*f.Keep {
		f.compact()
		return f.rewrite()
	}
	return f.appendLine(m)
}

func (f *File) Recent(context.Context) ([]shalom.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]shalom.Message(nil), f.msgs...), nil
}

// SetKeep is how many recent messages stay whole: more where the model has room for them.
func (f *File) SetKeep(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Keep = n
}

// Clear forgets everything on this device.
func (f *File) Clear() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = nil
	if f.Path == "" {
		return nil
	}
	err := os.Remove(f.Path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// compact folds all but the last Keep messages into one short system note, without a model call:
// each old user turn and its answer become one clipped line.
func (f *File) compact() {
	cut := len(f.msgs) - f.Keep
	old, rest := f.msgs[:cut], f.msgs[cut:]
	var lines []string
	for _, m := range old {
		if m.Role == "system" && strings.HasPrefix(m.Content, summaryHead) {
			for _, l := range strings.Split(strings.TrimPrefix(m.Content, summaryHead), "\n") {
				if l = strings.TrimSpace(l); l != "" {
					lines = append(lines, l)
				}
			}
			continue
		}
		who := "user"
		if m.Role == "assistant" {
			who = "shalom"
		}
		lines = append(lines, "- "+who+": "+clip(m.Content, 100))
	}
	if len(lines) > f.SummaryLines {
		lines = lines[len(lines)-f.SummaryLines:]
	}
	f.msgs = append([]shalom.Message{{Role: "system", Content: summaryHead + strings.Join(lines, "\n")}}, rest...)
}

const summaryHead = "Earlier in this conversation (compacted):\n"

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func (f *File) appendLine(m shalom.Message) error {
	if f.Path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	w, err := os.OpenFile(f.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(m)
	_, err = fmt.Fprintf(w, "%s\n", b)
	return errorsJoin(err, w.Close())
}

func (f *File) rewrite() error {
	if f.Path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	var b strings.Builder
	for _, m := range f.msgs {
		j, _ := json.Marshal(m)
		b.Write(j)
		b.WriteByte('\n')
	}
	tmp := f.Path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.Path)
}

func errorsJoin(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
