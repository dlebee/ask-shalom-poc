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
)

// An engine writes down one whole recording, the file at path or audio: nothing is cut and nobody is filtered. With hints it is told the
// app's special words first, where it can be.
type engine struct {
	ID, Name, Note string
	text           func(path string, audio []float32, hints bool) (string, error)
	warm           func()
}

func whisperEngine(id, name, note, dir, alt string) engine {
	w := localvoice.NewWhisper(dir, alt)
	return engine{id, name, note, func(_ string, a []float32, hints bool) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return w.Text(ctx, a, hints)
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
	return engine{"parakeet", "Parakeet Ultra", "NVIDIA's model as retrained by Moondream. Runs on this Mac.", func(_ string, a []float32, _ bool) (string, error) {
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
	ask := func(path string, hints bool) (string, error) {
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
		if hints {
			path = "+" + path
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
	return engine{"apple", "Apple", "Built into macOS 26. Runs on this Mac.", func(p string, a []float32, hints bool) (string, error) {
		if p == "" { // it reads files only
			f, err := os.CreateTemp("", "voicelab-*.wav")
			if err != nil {
				return "", err
			}
			p = f.Name()
			defer os.Remove(p)
			_, err = f.Write(localvoice.WAV(a))
			if err = errors.Join(err, f.Close()); err != nil {
				return "", err
			}
		}
		return ask(p, hints)
	}, func() {
		f := filepath.Join(os.TempDir(), "voicelab-quiet.wav")
		if os.WriteFile(f, localvoice.WAV(make([]float32, localvoice.Rate)), 0o600) == nil {
			_, _ = ask(f, false)
			os.Remove(f)
		}
	}}
}
