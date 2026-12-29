package target

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

func TestWriteCommand(t *testing.T) {
	home := t.TempDir()
	data := bytes.Repeat([]byte("a\x00\n"), 50000)
	c := WriteCommand("p.png", len(data))
	cmd := exec.Command(c[0], c[1:]...)
	cmd.Env, cmd.Stdin = append(os.Environ(), "HOME="+home), bytes.NewReader(append(data, "more"...))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	at, err := Written(0, string(out))
	if b, _ := os.ReadFile(at); err != nil || !bytes.Equal(b, data) {
		t.Fatalf("%q %v", at, err)
	}
	cmd = exec.Command(c[0], c[1:]...) // cut short
	cmd.Env, cmd.Stdin = append(os.Environ(), "HOME="+home), bytes.NewReader(data[:10])
	if cmd.Run() == nil {
		t.Error("half a picture is fine")
	}
}
