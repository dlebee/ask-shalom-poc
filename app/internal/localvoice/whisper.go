package localvoice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The models, from their official repositories, pinned by checksum. small.en at q5_1 was the best
// trade on an M3 Pro (2026-12-27): 0.2 s a sentence; base.en misspelled names, large-v3-turbo took 0.7 s.
type model struct {
	file, url, sha string
	size           int64
}

var (
	speechModel = model{"ggml-small.en-q5_1.bin", "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.en-q5_1.bin",
		"bfdff4894dcb76bbf647d56263ea2a96645423f1669176f4844a1bf8e478ad30", 190098681}
	vadModel = model{"ggml-silero-v6.2.0.bin", "https://huggingface.co/ggml-org/whisper-vad/resolve/main/ggml-silero-v6.2.0.bin",
		"2aa269b785eeb53a82983a20501ddf7c1d9c48e33ab63a41391ac6c9f7fb6987", 885098}
	models = []model{vadModel, speechModel}
)

func (m model) present(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, m.file))
	return err == nil && st.Size() == m.size
}

// fetch downloads m into dir. A file only gets its name once its checksum is right.
func (m model) fetch(ctx context.Context, dir string, got func(n int64)) error {
	to := filepath.Join(dir, m.file)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading %s: %s", m.file, res.Status)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(m.file)+".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h, counter(got)), io.LimitReader(res.Body, m.size+1))
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != m.sha {
		return fmt.Errorf("%s arrived damaged; try again", m.file)
	}
	return os.Rename(tmp.Name(), to)
}

type counter func(int64)

func (c counter) Write(p []byte) (int, error) { c(int64(len(p))); return len(p), nil }

// findTool looks next to the app's own program first, where the bundle has it (build/darwin/whisper.sh),
// then on PATH and where Homebrew puts things, for running outside a bundle.
func findTool(name string) string {
	if self, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(self), name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if st, err := os.Stat(filepath.Join(d, name)); err == nil && !st.IsDir() {
			return filepath.Join(d, name)
		}
	}
	return ""
}

// whisper keeps one whisper-server with the model loaded, on a private socket, from the first word
// until it has been idle for idleAfter.
type whisper struct {
	dir string // models
	alt string // another speech model than the app's own

	mu    sync.Mutex
	http  *http.Client
	stop  func()
	idle  *time.Timer
	hints []string
	plain bool // no hints at all
}

const idleAfter = 10 * time.Minute

func (w *whisper) start(ctx context.Context) (*http.Client, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.http != nil {
		w.idle.Reset(idleAfter)
		return w.http, nil
	}
	bin := findTool("whisper-server")
	if bin == "" {
		return nil, errors.New(needWhisper)
	}
	speech := filepath.Join(w.dir, speechModel.file)
	if w.alt != "" {
		speech = w.alt
	}
	run, err := os.MkdirTemp("", "shalom")
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(run, "w.sock")
	// The shell waits on our end of its stdin, so the server dies with the app even if it crashes.
	cmd := exec.Command("/bin/sh", "-c", `"$@" </dev/null >/dev/null 2>&1 & p=$!; read _; kill $p`, "sh",
		bin, "-m", speech, "--host", sock, "--vad", "-vm", filepath.Join(w.dir, vadModel.file), "-sns", "-t", "4")
	hold, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	stop := func() { hold.Close(); _ = cmd.Wait(); os.RemoveAll(run) }
	cl := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	deadline := time.Now().Add(20 * time.Second)
	for {
		if res, err := cl.Get("http://whisper/"); err == nil {
			res.Body.Close()
			break
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			stop()
			return nil, errors.New("speech to text (whisper-server) did not start")
		}
		time.Sleep(30 * time.Millisecond)
	}
	w.http, w.stop = cl, stop
	w.idle = time.AfterFunc(idleAfter, w.close)
	return cl, nil
}

func (w *whisper) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.http != nil {
		w.idle.Stop()
		w.stop()
		w.http, w.stop = nil, nil
	}
}

// made is what Whisper writes when it hears nothing much: it learned from videos with subtitles.
var made = regexp.MustCompile(`(?i)^\W*((thanks|thank you)( so much| very much)? for watching|(please )?(like and )?subscribe( to (my|our|the) channel)?|(subtitles?|captions?) (by|provided by) .*)\W*$`)

// Whisper marks sounds as [music] or (coughs).
var marks = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)|♪`)

// clearFrom is how sure Whisper has to be of its words, as the mean log probability of its worst part. Of 35 clear
// phrases made by voices of this Mac all were above -0.17; of the same ones played backwards 25 were below it, and the
// other 10 looked as sure as real ones, so a stricter limit gains nothing (2026-12-30). Real people are less even.
const clearFrom = -0.25

func (w *whisper) transcribe(ctx context.Context, audio []float32) (string, error) {
	t, _, err := w.hear(ctx, audio)
	return t, err
}

// hear is transcribe, and whether the words are clear.
func (w *whisper) hear(ctx context.Context, audio []float32) (string, bool, error) {
	cl, err := w.start(ctx)
	if err != nil {
		return "", false, err
	}
	var body bytes.Buffer
	f := multipart.NewWriter(&body)
	part, _ := f.CreateFormFile("file", "speech.wav")
	part.Write(wavBytes(audio, Rate))
	f.WriteField("response_format", "verbose_json")
	f.WriteField("temperature", "0")
	f.WriteField("prompt", w.prompt())
	f.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://whisper/inference", &body)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", f.FormDataContentType())
	res, err := cl.Do(req)
	if err != nil {
		return "", false, err
	}
	defer res.Body.Close()
	var out struct {
		Text, Error string
		Segments    []struct {
			Sure float64 `json:"avg_logprob"`
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return "", false, err
	}
	if out.Error != "" {
		return "", false, errors.New("speech to text: " + out.Error)
	}
	text := strings.Join(strings.Fields(marks.ReplaceAllString(out.Text, " ")), " ")
	if strings.Trim(text, " .,!?-") == "" || made.MatchString(text) {
		return "", true, nil
	}
	if strings.Contains(w.prompt(), text) { // it says its prompt back when it hears no words
		return text, false, nil
	}
	for _, x := range out.Segments {
		if x.Sure < clearFrom {
			return text, false, nil
		}
	}
	return text, true, nil
}

// prompt shows whisper the names it may hear, in full sentences: it copies the style of its prompt.
func (w *whisper) prompt() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.plain {
		return ""
	}
	p := "Hey Shalom, show me the pane. Open the other pane, and put both panes side by side. Which session is in that silo? Ask the agent on Kevaso to run the tests, and Grok to open a pull request. Check the kubeconfig and the endpoint."
	if len(w.hints) > 0 {
		p += " We work with " + strings.Join(w.hints, ", ") + "."
	}
	return p
}
