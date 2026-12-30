package localvoice

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// Kokoro 82M (Apache-2.0): natural voices, half a second to the first words on an M3 Pro.

// speakerIDs are places in the model's voices.bin.
var speakerIDs = map[string]int{"heart": 3, "bella": 2, "nicole": 6, "sarah": 9, "michael": 16, "fenrir": 14, "puck": 18, "emma": 21, "george": 26}

var speakerNames = []shalom.VoiceName{
	{ID: "heart", Label: "Heart, warm"}, {ID: "bella", Label: "Bella, lively"}, {ID: "nicole", Label: "Nicole, soft"}, {ID: "sarah", Label: "Sarah, calm"},
	{ID: "michael", Label: "Michael, steady"}, {ID: "fenrir", Label: "Fenrir, deep"}, {ID: "puck", Label: "Puck, bright"},
	{ID: "emma", Label: "Emma, British"}, {ID: "george", Label: "George, British"},
}

type kokoro struct {
	dir string

	mu   sync.Mutex
	tts  *sherpa.OfflineTts
	idle *time.Timer
}

func (k *kokoro) present() bool {
	_, err := os.Stat(filepath.Join(k.dir, kokoroDir, "model.onnx"))
	return err == nil
}

func (k *kokoro) say(text, speaker string, speed float64) ([]float32, int, error) {
	id, ok := speakerIDs[speaker]
	if !ok || !k.present() {
		return nil, 0, errors.New("no such speaker here")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tts == nil {
		d := filepath.Join(k.dir, kokoroDir)
		var c sherpa.OfflineTtsConfig
		c.Model.Kokoro = sherpa.OfflineTtsKokoroModelConfig{Model: filepath.Join(d, "model.onnx"), Voices: filepath.Join(d, "voices.bin"),
			Tokens: filepath.Join(d, "tokens.txt"), DataDir: filepath.Join(d, "espeak-ng-data"),
			Lexicon: filepath.Join(d, "lexicon-us-en.txt") + "," + filepath.Join(d, "lexicon-zh.txt"), LengthScale: 1}
		c.Model.NumThreads, c.Model.Provider, c.MaxNumSentences = 4, "cpu", 1
		if k.tts = sherpa.NewOfflineTts(&c); k.tts == nil {
			return nil, 0, errors.New("the speaker would not load")
		}
		k.idle = time.AfterFunc(idleAfter, k.close) // it takes half a gigabyte
	}
	k.idle.Reset(idleAfter)
	a := k.tts.Generate(text, id, float32(speed))
	if a == nil || len(a.Samples) == 0 {
		return nil, 0, errors.New("the speaker said nothing")
	}
	return a.Samples, a.SampleRate, nil
}

func (k *kokoro) close() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tts != nil {
		k.idle.Stop()
		sherpa.DeleteOfflineTts(k.tts)
		k.tts = nil
	}
}
