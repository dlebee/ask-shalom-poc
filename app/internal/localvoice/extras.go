package localvoice

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// The downloads behind listening to one person and the natural speakers, pinned by checksum.
const (
	tseDir    = "one-voice"
	tseAt     = "https://huggingface.co/ferdinandl007/REAL-TSE-BSRNN-CoreML/resolve/0e0e5d89d027e25fed420e0d9b26cea2c28b5967/"
	kokoroDir = "kokoro-multi-lang-v1_0"
)

var (
	matchModel = model{"3dspeaker_eres2net_en_voxceleb.onnx", "https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/3dspeaker_speech_eres2net_sv_en_voxceleb_16k.onnx",
		"c4947caf150b8502fdd75bbe4089b971ab1ec42e90ee3ba547faca2cde44d9ee", 26485264}
	mineModels = append([]model{matchModel}, tse(
		"BSRNNSeparator8s.mlmodelc/analytics/coremldata.bin", "a880db22df2de79685df74662fde4c0be2c023190c0841a880f33e1d23a40ac5", 243,
		"BSRNNSeparator8s.mlmodelc/coremldata.bin", "f46aecde083f10a86bbef255156a769cdbb24a9c1b081ec1e9cd29b31bf0f824", 484,
		"BSRNNSeparator8s.mlmodelc/metadata.json", "0c3ed29d3c715ddb9c329deb65b1761ab058b74fd90339c54fac58dc13c4ae83", 2507,
		"BSRNNSeparator8s.mlmodelc/model.mil", "8d6cc00be6c2b41dab269cc20f7eef7c06e1ef7cd129f33e2233ec3ec5f403ca", 763769,
		"BSRNNSeparator8s.mlmodelc/weights/weight.bin", "4ea469085f97e04def3333e0a875844734f44c67557abbdf652e921785345fe5", 43894720,
		"BSRNNSpeakerEmbedding.mlmodelc/analytics/coremldata.bin", "79809ba0f7f83fbfe9f2b4b1d6c71ed947d1b59d1f2ceaee72ac35389ffe7a5b", 243,
		"BSRNNSpeakerEmbedding.mlmodelc/coremldata.bin", "b62493c05a9244784f0b378a046b85ca78ca58fdc05f953bccce566a93a11763", 449,
		"BSRNNSpeakerEmbedding.mlmodelc/metadata.json", "47a365db11e1e77f9c80fbfe3e062c57ede94390b8ea4eface3fdb9b71380aad", 2500,
		"BSRNNSpeakerEmbedding.mlmodelc/model.mil", "c698c2d0667bf84386990c00513420534a40dc86d960149adbdfd160ffbd19ac", 125208,
		"BSRNNSpeakerEmbedding.mlmodelc/weights/weight.bin", "b333e57b39038a8eaf45329ffad315d967778096b59d63a72c8a61b82edb463c", 12425792,
	)...)
	kokoroPack = model{kokoroDir + ".tar.bz2", "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/" + kokoroDir + ".tar.bz2",
		"554078e536e7f426be00f3bda601307dbc26b3baa3607af962abe61fe167c25c", 349894751}
)

func tse(v ...any) (out []model) {
	for i := 0; i < len(v); i += 3 {
		out = append(out, model{filepath.Join(tseDir, v[i].(string)), tseAt + v[i].(string), v[i+1].(string), int64(v[i+2].(int))})
	}
	return out
}

func left(dir string, ms []model) (need []model, size int64) {
	for _, m := range ms {
		if !m.present(dir) {
			need, size = append(need, m), size+m.size
		}
	}
	return need, size
}

func megabytes(n int64) int { return int((n + 999_999) / 1_000_000) }

func (v *Voice) Extras() shalom.VoiceExtras {
	x := shalom.VoiceExtras{Speakers: speakerNames}
	_, n := left(v.w.dir, mineModels)
	x.MineMB = megabytes(n)
	if !v.k.present() {
		x.SpeakersMB = megabytes(kokoroPack.size)
	}
	if p := v.me.learned(); p != nil {
		x.Learned = p.Made.Format("2006-01-02T15:04:05Z07:00")
	}
	return x
}

func (v *Voice) InstallExtra(ctx context.Context, id string, progress func(int)) error {
	need := []model{kokoroPack}
	switch id {
	case "mine":
		need, _ = left(v.w.dir, mineModels)
	case "speakers":
		if v.k.present() {
			return nil
		}
	default:
		return errors.New("no such download: " + id)
	}
	if err := v.download(ctx, need, progress); err != nil || id == "mine" {
		return err
	}
	pack := filepath.Join(v.w.dir, kokoroPack.file)
	defer os.Remove(pack)
	return unpack(pack, v.w.dir, kokoroDir)
}

// unpack puts the one folder of a tar.bz2 in dir, whole or not at all.
func unpack(pack, dir, folder string) error {
	f, err := os.Open(pack)
	if err != nil {
		return err
	}
	defer f.Close()
	tmp, err := os.MkdirTemp(dir, "unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	root, err := os.OpenRoot(tmp) // nothing in the archive can write outside it
	if err != nil {
		return err
	}
	defer root.Close()
	t := tar.NewReader(bzip2.NewReader(f))
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(strings.TrimPrefix(h.Name, "./"))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				return err
			}
			o, err := root.Create(name)
			if err != nil {
				return err
			}
			_, err = io.Copy(o, t)
			if err = errors.Join(err, o.Close()); err != nil {
				return err
			}
		}
	}
	to := filepath.Join(dir, folder)
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return os.Rename(filepath.Join(tmp, folder), to)
}

func (v *Voice) Tune(o shalom.VoiceOptions) {
	v.mu.Lock()
	v.opt = o
	v.mu.Unlock()
}

func (v *Voice) Learn(ctx context.Context, progress func(float64)) error {
	return v.me.learn(ctx, v.src, progress)
}

func (v *Voice) Forget() error { return v.me.forget() }

// only is the owner's voice when nobody else is to be heard, else nil.
func (v *Voice) only() *voicePrint {
	v.mu.Lock()
	on := v.opt.OnlyMe
	v.mu.Unlock()
	if !on {
		return nil
	}
	if n, _ := left(v.w.dir, mineModels); len(n) > 0 {
		return nil
	}
	return v.me.learned()
}
