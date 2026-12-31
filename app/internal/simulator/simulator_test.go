package simulator

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const phone = "ios:7A9DAC53-2E32-4EEA-ADBD-8959C337AB4C"

// fakes are tools that write down what they were asked.
func fakes(t *testing.T) (*All, func() string) {
	dir := t.TempDir()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 101, 201))); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "pic"), b.Bytes(), 0o600)
	raw := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, 1201), 201)
	raw = append(raw, 1, 0, 0, 0, 1, 0, 0, 0)
	raw = append(raw, bytes.Repeat([]byte{200, 40, 40, 255}, 1201*201)...)
	_ = os.WriteFile(filepath.Join(dir, "raw"), raw, 0o600)
	tool := func(name, body string) string {
		at := filepath.Join(dir, name)
		if err := os.WriteFile(at, []byte("#!/bin/sh\ncd '"+dir+"'\necho \""+name+" $*\" >> log\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return at
	}
	tools := Tools{
		XcodeSelect: tool("select", "echo /X"), Open: tool("open", ""),
		Xcrun: tool("xcrun", `case "$2" in
list) echo '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-26-3":[{"udid":"7A9DAC53-2E32-4EEA-ADBD-8959C337AB4C","name":"iPhone 17","state":"Shutdown"}],"com.apple.CoreSimulator.SimRuntime.watchOS-26-0":[{"udid":"B41C6131-4F15-4B79-962D-FF131B5E4066","name":"Watch","state":"Booted"}]}}';;
io) cat pic;;
boot) [ -e nope ] && { echo "An error" >&2; echo "Unable to boot" >&2; exit 1; }; true;;
esac`),
		ADB: tool("adb", `case "$*" in
devices) echo "List of devices attached"; [ -e on ] && echo "emulator-5554	device"; echo "R5CT123	device"; true;;
*"avd name") printf 'Pixel_7\r\nOK\r\n';;
*getprop*) echo 1;;
*screencap*) echo "[Warning] two screens"; cat raw;;
*"emu kill") rm on;;
esac`),
		Emulator: tool("emulator", `case "$1" in
-list-avds) echo "INFO | about storage"; echo Pixel_7;;
*) touch on; while [ -e on ]; do sleep 0.05; done;;
esac`),
	}
	return New(func() Tools { return tools }), func() string {
		l, _ := os.ReadFile(filepath.Join(dir, "log"))
		_ = os.Remove(filepath.Join(dir, "log"))
		return string(l)
	}
}

func find(l List, id string) Device {
	i := slices.IndexFunc(l.Devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return Device{}
	}
	return l.Devices[i]
}

func TestApple(t *testing.T) {
	a, log := fakes(t)
	ctx := t.Context()
	l := a.List(ctx)
	if d := find(l, phone); d.State != "off" || d.System != "iOS 26.3" || d.Ours || len(l.Devices) != 3 {
		t.Fatalf("%+v", l)
	}
	if err := a.Off(ctx, "ios:B41C6131-4F15-4B79-962D-FF131B5E4066"); err == nil {
		t.Fatal("one that others started was turned off")
	}
	if err := a.Boot(ctx, phone); err != nil {
		t.Fatal(err)
	}
	log()
	p, err := a.Look(ctx, phone, "")
	if err != nil || !strings.HasPrefix(p.Data, "data:image/png;base64,") {
		t.Fatal(p, err)
	}
	if again, err := a.Look(ctx, phone, p.Version); err != nil || !again.Same || again.Data != "" {
		t.Fatal(again, err)
	}
	if err := a.Touch(ctx, phone, .5, .5, .5, .5, 50); err == nil {
		t.Fatal("tapped on an iPhone")
	}
	for _, f := range []error{a.Link(ctx, phone, "example.com"), a.Link(ctx, phone, "shop://cart"), a.Dark(ctx, phone, true), a.Off(ctx, phone)} {
		if f != nil {
			t.Fatal(f)
		}
	}
	for _, bad := range []string{"", "file:///etc/passwd", "a b:c", "-x:y"} {
		if a.Link(ctx, phone, bad) == nil {
			t.Error("opened", bad)
		}
	}
	for _, id := range []string{"ios:booted", "ios:--help", "android:-x", "x", ""} {
		if a.Boot(ctx, id) == nil {
			t.Error("started", id)
		}
	}
	got := log()
	for _, w := range []string{"openurl 7A9DAC53-2E32-4EEA-ADBD-8959C337AB4C https://example.com\n", " shop://cart\n", "appearance dark\n", "shutdown 7A9DAC53"} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in %s", w, got)
		}
	}
	if strings.Contains(got, "passwd") || strings.Contains(got, "help") {
		t.Error(got)
	}
	_ = a.Boot(ctx, phone)
	if err := a.Window(ctx, phone); err != nil {
		t.Fatal(err)
	}
	if got := log(); !strings.Contains(got, "-DetachOnWindowClose YES -DetachOnAppQuit YES") {
		t.Error("closing Apple's window turns it off:", got)
	}
	if err := a.Off(ctx, phone); err != nil { // it is still ours
		t.Error(err)
	}
	_ = a.Boot(ctx, phone)
	if d := find(a.List(ctx), phone); d.State == "off" && a.Off(ctx, phone) == nil {
		t.Error("still ours after it was turned off somewhere else")
	}
}

func TestAndroid(t *testing.T) {
	a, log := fakes(t)
	ctx := t.Context()
	id := "android:Pixel_7"
	if d := find(a.List(ctx), id); d.State != "off" || d.Name != "Pixel 7" {
		t.Fatalf("%+v", d)
	}
	if _, err := a.Look(ctx, id, ""); err == nil {
		t.Fatal("a picture of one that is off")
	}
	if err := a.Boot(ctx, id); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); find(a.List(ctx), id).State != "on"; {
		if time.Now().After(end) {
			t.Fatal("it doesn't start")
		}
	}
	p, err := a.Look(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.Data, "data:image/jpeg;base64,"))
	i, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || i.Bounds().Dx() != 600 || i.Bounds().Dy() != 100 {
		t.Fatal(err)
	}
	if r, g, _, _ := i.At(300, 50).RGBA(); r>>8 < 190 || g>>8 > 50 {
		t.Error("other colours", r>>8, g>>8)
	}
	log()
	for _, err := range []error{a.Touch(ctx, id, .5, .25, 1, 2, 9), a.Type(ctx, id, `it's $(id) "x"; ls`), a.Press(ctx, id, "home"), a.Link(ctx, id, "localhost:3000/a?b=1&c='"), a.Dark(ctx, id, false)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := log()
	for _, w := range []string{
		"-s emulator-5554 shell input swipe 600 50 1200 200 50\n", `input text 'it'\''s%s$(id)%s"x";%sls'` + "\n", "input keyevent 3\n", `VIEW -d 'http://localhost:3000/a?b=1&c='\'''` + "\n", "night no\n",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in %s", w, got)
		}
	}
	if a.Type(ctx, id, "é") == nil || a.Type(ctx, id, "a\nb") == nil || a.Press(ctx, id, "power; ls") == nil {
		t.Error("that went through")
	}
	if err := a.Off(ctx, id); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); find(a.List(ctx), id).State != "off"; {
		if time.Now().After(end) {
			t.Fatal("it doesn't stop")
		}
	}
}

func TestNoTools(t *testing.T) {
	l := New(func() Tools { return Tools{XcodeSelect: "/usr/bin/false"} }).List(t.Context())
	if len(l.Devices) != 0 || !strings.Contains(l.IOS, "Xcode") || !strings.Contains(l.Android, "Android Studio") {
		t.Fatalf("%+v", l)
	}
}

// TestForReal starts an Android of this Mac: ASKSHALOM_AVD=name.
func TestForReal(t *testing.T) {
	name := os.Getenv("ASKSHALOM_AVD")
	if name == "" {
		t.Skip("ASKSHALOM_AVD isn't set")
	}
	a, id, ctx := New(Found), "android:"+name, context.Background()
	if err := a.Boot(ctx, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Off(ctx, id); err != nil {
			t.Error(err)
		}
		for end := time.Now().Add(40 * time.Second); find(a.List(ctx), id).State != "off" && time.Now().Before(end); time.Sleep(time.Second) {
		}
		t.Log("then", find(a.List(ctx), id))
	}()
	began := time.Now()
	for find(a.List(ctx), id).State != "on" {
		if a.fails[id] != "" || time.Since(began) > 4*time.Minute {
			t.Fatal("it doesn't start", a.fails[id])
		}
		time.Sleep(2 * time.Second)
	}
	t.Log("on after", time.Since(began))
	time.Sleep(8 * time.Second)
	look := func(have string) Picture {
		p, err := a.Look(ctx, id, have)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	home := look("")
	began = time.Now()
	for range 5 {
		look("")
	}
	t.Log("a picture takes", time.Since(began)/5)
	if err := a.Touch(ctx, id, .5, .8, .5, .2, 300); err != nil { // the list of apps comes up
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	apps := look(home.Version)
	if err := a.Type(ctx, id, "clock it's"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	typed := look(apps.Version)
	if err := a.Press(ctx, id, "home"); err != nil {
		t.Fatal(err)
	}
	if apps.Same || typed.Same {
		t.Error("nothing changed", apps.Same, typed.Same)
	}
	if out := os.Getenv("ASKSHALOM_PICTURES"); out != "" {
		for n, p := range map[string]Picture{"home": home, "apps": apps, "typed": typed} {
			_, d, _ := strings.Cut(p.Data, ",")
			b, _ := base64.StdEncoding.DecodeString(d)
			_ = os.WriteFile(filepath.Join(out, n+".jpg"), b, 0o600)
		}
	}
}

func TestStrokes(t *testing.T) {
	if s, ok := strokes("aZ1! ~\n"); !ok || s != "key 0 4\nkey 1 29\nkey 0 30\nkey 1 30\nkey 0 44\nkey 1 53\nkey 0 40\n" {
		t.Error(s, ok)
	}
	for r := ' '; r <= '~'; r++ {
		if _, ok := strokes(string(r)); !ok {
			t.Errorf("no key for %q", r)
		}
	}
	for _, s := range []string{"é", "a\x00", "\x1b", "\b", "\r"} {
		if _, ok := strokes(s); ok {
			t.Errorf("a key for %q", s)
		}
	}
}

// TestHand plays an Xcode whose simulators can be touched, and one where that breaks.
func TestHand(t *testing.T) {
	a, log := fakes(t)
	tools := a.tools()
	at := filepath.Join(t.TempDir(), "hand")
	_ = os.WriteFile(at, []byte(`#!/bin/sh
echo "$*" >> "$0.log"
[ -e "$0.no" ] && { echo "error no parts"; exit 1; }
echo ready
while read -r l; do
  echo "$l" >> "$0.log"
  case "$l" in
  "look 7-1") echo same;;
  look*) printf 'picture 7-1 4\nJPEG';;
  lock) exit 1;;
  esac
done
echo end >> "$0.log"
`), 0o755)
	tools.Hand = []string{at}
	a.tools = func() Tools { return tools }
	ctx := t.Context()
	log()
	p, err := a.Look(ctx, phone, "")
	if err != nil || !p.Touch || p.Version != "7-1" || p.Data != "data:image/jpeg;base64,SlBFRw==" {
		t.Fatal(p, err)
	}
	if p, err = a.Look(ctx, phone, "7-1"); err != nil || !p.Same || !p.Touch {
		t.Fatal(p, err)
	}
	for _, err := range []error{
		a.Finger(ctx, phone, "down", .5, 2), a.Finger(ctx, phone, "move", .25, .5), a.Finger(ctx, phone, "up", .25, .5),
		a.Press(ctx, phone, "home"), a.Press(ctx, phone, "enter"), a.Type(ctx, phone, "Hi"), a.Type(ctx, phone, "é"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{a.Finger(ctx, phone, "up\nlock", 0, 0), a.Finger(ctx, "android:x", "up", 0, 0), a.Press(ctx, phone, "apps")} {
		if err == nil {
			t.Error("that worked")
		}
	}
	if _, err := a.Look(ctx, phone, "1\nlock"); err != nil {
		t.Fatal(err)
	}
	said, _ := os.ReadFile(at + ".log")
	want := "hold-simulator 7A9DAC53-2E32-4EEA-ADBD-8959C337AB4C /X\nlook \nlook 7-1\ndown 0.50000 1.00000\nmove 0.25000 0.50000\nup 0.25000 0.50000\nhome\nkey 0 40\nkey 1 11\nkey 0 12\nkey 2 25\nlook \n"
	if strings.ReplaceAll(string(said), "look\n", "look \n") != want {
		t.Errorf("%q", said)
	}
	if l := log(); !strings.Contains(l, "pbcopy") || strings.Contains(l, "screenshot") {
		t.Error(l)
	}
	// It breaks, and can't be started again: then it is only looked at.
	_ = os.WriteFile(at+".no", nil, 0o600)
	_ = a.Press(ctx, phone, "lock")
	for range 2 {
		if p, err := a.Look(ctx, phone, ""); err != nil || p.Touch || !strings.HasPrefix(p.Data, "data:image/png") {
			t.Fatal(p, err)
		}
	}
	if err := a.Finger(ctx, phone, "down", 0, 0); err == nil {
		t.Error("touched without a hand")
	}
	said, _ = os.ReadFile(at + ".log")
	if n := strings.Count(string(said), "hold-simulator"); n != 2 {
		t.Error("started", n, "times")
	}
}
