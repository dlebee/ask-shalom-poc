package localvoice

import (
	"path/filepath"
	"testing"
)

func TestAlone(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "voice", "lock")
	free, err := alone(lock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alone(lock); err != errOther {
		t.Fatalf("a second one listens too: %v", err)
	}
	free()
	again, err := alone(lock)
	if err != nil {
		t.Fatalf("still taken after the first stopped: %v", err)
	}
	again()
	if free, err := alone(""); err != nil {
		t.Fatal(err)
	} else {
		free()
	}
}
