package backend

import (
	"encoding/base64"
	"testing"
)

func TestDropped(t *testing.T) {
	var got []Drop
	b := &Backend{emit: func(name string, data any) {
		if name == EventDropped {
			got = append(got, data.(Drop))
		}
	}}
	raw, _ := base64.StdEncoding.DecodeString(dot)
	b.Dropped(raw, 10, 20, "")
	b.Dropped(nil, 1, 2, "it is gone")
	b.Dropped([]byte("\x00\x00\x00\x24ftypheic...."), 0, 0, "")
	if len(got) != 3 || got[0].X != 10 || got[0].Y != 20 || got[1].Problem == "" {
		t.Fatalf("%+v", got)
	}
	if u := b.TakeDropped(got[0].ID); u != "data:image/png;base64,"+dot {
		t.Error(u)
	}
	if b.TakeDropped(got[0].ID) != "" || b.TakeDropped(got[1].ID) != "" {
		t.Error("given twice, or without a file")
	}
	if u := b.TakeDropped(got[2].ID); len(u) < 22 || u[:22] != "data:image/heic;base64" {
		t.Error(u)
	}
	for range 9 {
		b.Dropped(raw, 0, 0, "")
	}
	if len(b.drops.all) != mostDrops {
		t.Errorf("%d kept", len(b.drops.all))
	}
}
