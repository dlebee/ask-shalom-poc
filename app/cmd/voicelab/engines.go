package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

// An engine writes down one whole recording: nothing is cut and nobody is filtered.
type engine struct {
	ID, Name, Note string
	text           func(path string, audio []float32) (string, error)
	warm           func()
}

func whisperEngine(id, name, note, dir, alt string) engine {
	w := localvoice.NewWhisper(dir, alt)
	return engine{id, name, note, func(_ string, a []float32) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return w.Text(ctx, a)
	}, func() { _ = w.Warm() }}
}

func parakeetEngine(dir string) engine {
	var mu sync.Mutex
	var rec *sherpa.OfflineRecognizer
	load := func() {
		mu.Lock()
		defer mu.Unlock()
		if _, err := os.Stat(filepath.Join(dir, "encoder.int8.onnx")); rec != nil || err != nil {
			return
		}
		var c sherpa.OfflineRecognizerConfig
		c.FeatConfig = sherpa.FeatureConfig{SampleRate: localvoice.Rate, FeatureDim: 80}
		c.ModelConfig.Transducer = sherpa.OfflineTransducerModelConfig{Encoder: filepath.Join(dir, "encoder.int8.onnx"),
			Decoder: filepath.Join(dir, "decoder.int8.onnx"), Joiner: filepath.Join(dir, "joiner.int8.onnx")}
		c.ModelConfig.Tokens = filepath.Join(dir, "tokens.txt")
		c.ModelConfig.ModelType, c.ModelConfig.NumThreads, c.ModelConfig.Provider = "nemo_transducer", 4, "cpu"
		c.DecodingMethod = "greedy_search"
		rec = sherpa.NewOfflineRecognizer(&c)
	}
	return engine{"parakeet", "Parakeet Ultra", "NVIDIA's model as retrained by Moondream. Runs on this Mac.", func(_ string, a []float32) (string, error) {
		load()
		if rec == nil {
			return "", errors.New("the model isn't on this Mac")
		}
		s := sherpa.NewOfflineStream(rec)
		defer sherpa.DeleteOfflineStream(s)
		s.AcceptWaveform(localvoice.Rate, a)
		rec.Decode(s)
		return strings.TrimSpace(s.GetResult().Text), nil
	}, load}
}

// appleEngine talks to apple.swift, which stays open between recordings.
func appleEngine(bin string) engine {
	var mu sync.Mutex
	var in io.WriteCloser
	var out *bufio.Reader
	ask := func(path string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if in == nil {
			cmd := exec.Command(bin)
			i, err := cmd.StdinPipe()
			if err != nil {
				return "", err
			}
			o, err := cmd.StdoutPipe()
			if err != nil {
				return "", err
			}
			if err := cmd.Start(); err != nil {
				return "", errors.New("needs macOS 26 and a build made on it")
			}
			in, out = i, bufio.NewReader(o)
		}
		io.WriteString(in, path+"\n")
		line, err := out.ReadBytes('\n')
		if err != nil {
			in = nil
			return "", errors.New("Apple's engine stopped")
		}
		var r struct{ Text, Error string }
		if err := json.Unmarshal(line, &r); err != nil {
			return "", err
		}
		if r.Error != "" {
			return "", errors.New(r.Error)
		}
		return r.Text, nil
	}
	return engine{"apple", "Apple", "Built into macOS 26. Runs on this Mac.", func(p string, _ []float32) (string, error) { return ask(p) }, func() {
		f := filepath.Join(os.TempDir(), "voicelab-quiet.wav")
		if os.WriteFile(f, localvoice.WAV(make([]float32, localvoice.Rate)), 0o600) == nil {
			_, _ = ask(f)
			os.Remove(f)
		}
	}}
}

// today is the app exactly as it is: it cuts at pauses, and keeps only the owner's voice if that is on.
// It works on a copy of the saved voice, which it would otherwise add to.
type today struct {
	real, dir string // the app's folder, ours
	filter    bool
}

type feed chan []float32

func (f feed) Open(context.Context) (<-chan []float32, error) { return f, nil }

// heard is what the app would have sent, and what it left out as somebody else's.
type heard struct{ text, dropped string }

func (t *today) listen(frames feed) (<-chan heard, error) {
	home := filepath.Join(t.dir, "today")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	models := filepath.Join(home, "models")
	if _, err := os.Lstat(models); err != nil {
		if err := os.Symlink(filepath.Join(t.real, "models"), models); err != nil {
			return nil, err
		}
	}
	var s struct{ Voice struct{ OnlyMe bool } }
	if b, err := os.ReadFile(filepath.Join(t.real, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	mine := filepath.Join(home, "my-voice.json")
	b, err := os.ReadFile(filepath.Join(t.real, "my-voice.json"))
	if err == nil {
		err = os.WriteFile(mine, b, 0o600)
	} else {
		os.Remove(mine)
	}
	t.filter = err == nil && s.Voice.OnlyMe
	v := localvoice.New(models, frames, nil)
	v.Tune(shalom.VoiceOptions{OnlyMe: t.filter})
	in, err := v.Listen(context.Background())
	if err != nil {
		return nil, err
	}
	out := make(chan heard, 1)
	go func() {
		var kept, gone []string
		for tr := range in {
			if tr.Final && tr.Text != "" {
				kept = append(kept, tr.Text)
			}
			if tr.Dropped != "" {
				gone = append(gone, tr.Dropped)
			}
		}
		v.Close()
		out <- heard{strings.Join(kept, " "), strings.Join(gone, " … ")}
	}()
	return out, nil
}
