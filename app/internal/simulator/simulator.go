// Package simulator shows the iPhones, iPads and Androids that Xcode and the Android SDK simulate on this Mac, to be tapped and
// typed on right here. It does so with the tools those two come with. Apple's can't touch: for that see apple.go, and when that
// doesn't work with an Xcode, its simulators are only looked at here, and touched in Apple's own window.
package simulator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Device is one of them.
type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	System string `json:"system,omitempty"` // iOS 26.3
	Kind   string `json:"kind"`             // ios or android
	State  string `json:"state"`            // off, starting or on
	// Ours: it was started from here, so it can be turned off here, and is when the app closes.
	Ours bool `json:"ours,omitempty"`
}

// List is what there is, and for each kind why there is nothing.
type List struct {
	Devices []Device `json:"devices"`
	IOS     string   `json:"ios,omitempty"`
	Android string   `json:"android,omitempty"`
}

// Picture is what is on a screen.
type Picture struct {
	Data    string `json:"data,omitempty"` // a data: address
	Version string `json:"version"`
	Same    bool   `json:"same,omitempty"`  // it is still the one you have
	Touch   bool   `json:"touch,omitempty"` // it can be tapped and typed on here
}

// Tools are the programs it uses. Empty ones aren't there.
type Tools struct {
	XcodeSelect, Xcrun, Open, ADB, Emulator string
	Hand                                    []string // starts package hand: this very app
}

// Found are the tools of this Mac.
func Found() Tools {
	t := Tools{XcodeSelect: "/usr/bin/xcode-select", Xcrun: "/usr/bin/xcrun", Open: "/usr/bin/open"}
	if me, err := os.Executable(); err == nil {
		t.Hand = []string{me}
	}
	home, _ := os.UserHomeDir()
	for _, sdk := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), filepath.Join(home, "Library", "Android", "sdk")} {
		adb, emu := filepath.Join(sdk, "platform-tools", "adb"), filepath.Join(sdk, "emulator", "emulator")
		if _, err := os.Stat(adb); sdk == "" || err != nil {
			continue
		}
		t.ADB = adb
		if _, err := os.Stat(emu); err == nil {
			t.Emulator = emu
		}
		break
	}
	return t
}

// All are the simulators of this Mac.
type All struct {
	tools  func() Tools
	mu     sync.Mutex
	ours   map[string]bool
	procs  map[string]*exec.Cmd // the Android emulators started here
	fails  map[string]string    // why one ended by itself
	sizes  map[string]image.Point
	robots map[string]string // what adb calls those it found, so that not each picture asks for it

	holding sync.Mutex
	held    map[string]*held     // the Apple ones someone looks at
	without map[string]time.Time // when that didn't work
}

func New(tools func() Tools) *All {
	return &All{tools: tools, ours: map[string]bool{}, procs: map[string]*exec.Cmd{}, fails: map[string]string{}, sizes: map[string]image.Point{}, robots: map[string]string{},
		held: map[string]*held{}, without: map[string]time.Time{}}
}

// run gives what a tool says, or why it didn't work, in its own words.
func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "" {
		return nil, errors.New("the Android tools aren't on this Mac")
	}
	return runFor(ctx, 20*time.Second, name, args...)
}

func runFor(ctx context.Context, most time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.WaitDelay = time.Second
	var out, bad bytes.Buffer
	c.Stdout, c.Stderr = &out, &bad
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("the device doesn't answer")
		}
		if l := strings.TrimSpace(bad.String()); l != "" {
			return nil, errors.New(l[strings.LastIndex(l, "\n")+1:])
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// List looks for them.
func (a *All) List(ctx context.Context) List {
	l := List{Devices: []Device{}}
	a.mu.Lock()
	before := maps.Clone(a.ours)
	a.mu.Unlock()
	var ios, android []Device
	var wg sync.WaitGroup
	wg.Go(func() { ios, l.IOS = a.ios(ctx) })
	wg.Go(func() { android, l.Android = a.android(ctx) })
	wg.Wait()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range append(ios, android...) {
		if d.State == "on" || d.State == "starting" {
			d.Ours = a.ours[d.ID]
		} else if a.procs[d.ID] != nil {
			d.State, d.Ours = "starting", true
		} else if before[d.ID] { // turned off somewhere else, and whoever starts it next has it
			delete(a.ours, d.ID)
		}
		l.Devices = append(l.Devices, d)
	}
	return l
}

var runtimeName = regexp.MustCompile(`SimRuntime\.([A-Za-z]+)-(.+)$`)

func (a *All) ios(ctx context.Context) ([]Device, string) {
	t := a.tools()
	if _, err := run(ctx, t.XcodeSelect, "-p"); err != nil { // else asking opens a window that offers to install something
		return nil, "For iPhones and iPads, install Xcode from the App Store."
	}
	out, err := run(ctx, t.Xcrun, "simctl", "list", "-j", "devices", "available")
	if err != nil {
		return nil, "For iPhones and iPads, Xcode itself is needed, not only its command line tools."
	}
	var said struct {
		Devices map[string][]struct{ UDID, Name, State string }
	}
	if err := json.Unmarshal(out, &said); err != nil {
		return nil, "Xcode's list of simulators can't be read."
	}
	var l []Device
	for r, ds := range said.Devices {
		system := r
		if m := runtimeName.FindStringSubmatch(r); m != nil {
			system = m[1] + " " + strings.ReplaceAll(m[2], "-", ".")
		}
		for _, d := range ds {
			state := map[string]string{"Booted": "on", "Booting": "starting"}[d.State]
			if state == "" {
				state = "off"
			}
			l = append(l, Device{ID: "ios:" + d.UDID, Name: d.Name, System: system, Kind: "ios", State: state})
		}
	}
	if len(l) == 0 {
		return nil, "Xcode has no simulator to run yet. Add an iOS one in Xcode, Settings, Components."
	}
	slices.SortStableFunc(l, func(x, y Device) int {
		return strings.Compare(y.System+"\x00", x.System+"\x00")*2 + strings.Compare(x.Name, y.Name)
	})
	return l, ""
}

func (a *All) android(ctx context.Context) ([]Device, string) {
	t := a.tools()
	if t.ADB == "" {
		return nil, "For Android, install Android Studio."
	}
	running := a.running(ctx)
	var l []Device
	if t.Emulator != "" {
		out, _ := run(ctx, t.Emulator, "-list-avds")
		for n := range strings.Lines(string(out)) {
			if n = strings.TrimSpace(n); avd.MatchString(n) {
				l = append(l, Device{ID: "android:" + n, Name: strings.ReplaceAll(n, "_", " "), System: "Android", Kind: "android", State: "off"})
			}
		}
	}
	for id, serial := range running {
		i := slices.IndexFunc(l, func(d Device) bool { return d.ID == id })
		if i < 0 {
			l = append(l, Device{ID: id, Name: strings.ReplaceAll(strings.TrimPrefix(id, "android:"), "_", " "), System: "Android", Kind: "android"})
			i = len(l) - 1
		}
		l[i].State = "starting"
		if out, err := run(ctx, t.ADB, "-s", serial, "shell", "getprop sys.boot_completed"); err == nil && strings.TrimSpace(string(out)) == "1" {
			l[i].State = "on"
		}
	}
	if len(l) == 0 {
		return nil, "There is no Android emulator yet. Make one in Android Studio, Device Manager."
	}
	slices.SortFunc(l, func(x, y Device) int { return strings.Compare(x.Name, y.Name) })
	return l, ""
}

var (
	udid   = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)
	avd    = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)
	serial = regexp.MustCompile(`(?m)^(emulator-\d+)\s+device\b`)
)

// running are the Android emulators at work: ID -> what adb calls it. Phones on a cable aren't among them.
func (a *All) running(ctx context.Context) map[string]string {
	t, on := a.tools(), map[string]string{}
	out, err := run(ctx, t.ADB, "devices")
	if err != nil {
		return on
	}
	for _, m := range serial.FindAllStringSubmatch(string(out), -1) {
		id := "android:" + m[1]
		if out, err := run(ctx, t.ADB, "-s", m[1], "emu", "avd", "name"); err == nil {
			if n, _, _ := strings.Cut(string(out), "\n"); avd.MatchString(strings.TrimSpace(n)) {
				id = "android:" + strings.TrimSpace(n)
			}
		}
		on[id] = m[1]
	}
	return on
}

// apple gives the UDID of an ID, "" when it is no Apple one.
func apple(id string) string {
	if u, ok := strings.CutPrefix(id, "ios:"); ok && udid.MatchString(u) {
		return u
	}
	return ""
}

// robot gives what adb calls a running Android.
func (a *All) robot(ctx context.Context, id string) (string, error) {
	a.mu.Lock()
	s := a.robots[id]
	a.mu.Unlock()
	if s != "" {
		return s, nil
	}
	s = a.running(ctx)[id]
	a.mu.Lock()
	defer a.mu.Unlock()
	if s != "" {
		a.robots[id] = s
		return s, nil
	}
	if why := a.fails[id]; why != "" {
		return "", errors.New(why)
	}
	return "", errors.New("that device isn't on")
}

// Boot starts one, without a window of its own. It takes a while until it is on.
func (a *All) Boot(ctx context.Context, id string) error {
	if u := apple(id); u != "" {
		if _, err := run(ctx, a.tools().Xcrun, "simctl", "boot", u); err != nil {
			return err
		}
		a.mu.Lock()
		a.ours[id] = true
		a.mu.Unlock()
		return nil
	}
	name, ok := strings.CutPrefix(id, "android:")
	if t := a.tools(); !ok || !avd.MatchString(name) || t.Emulator == "" {
		return errors.New("that device isn't there")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.procs[id] != nil {
		return nil
	}
	c := exec.Command(a.tools().Emulator, "-avd", name, "-no-window", "-no-audio", "-no-boot-anim", "-no-snapshot-save")
	var said tail
	c.Stdout, c.Stderr = &said, &said
	if err := c.Start(); err != nil {
		return err
	}
	a.procs[id], a.ours[id] = c, true
	delete(a.fails, id)
	go func() {
		err := c.Wait()
		a.mu.Lock()
		defer a.mu.Unlock()
		if err != nil && a.ours[id] {
			a.fails[id] = "The emulator ended by itself. " + said.last()
		}
		delete(a.procs, id)
		delete(a.ours, id)
		delete(a.robots, id)
	}()
	return nil
}

// tail keeps the end of what a program says.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-4000):]
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	l := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	for _, s := range slices.Backward(l) {
		if strings.Contains(s, "FATAL") || strings.Contains(s, "ERROR") {
			return s
		}
	}
	return l[len(l)-1]
}

// Off turns off one that was started here.
func (a *All) Off(ctx context.Context, id string) error {
	a.mu.Lock()
	mine := a.ours[id]
	a.mu.Unlock()
	if !mine {
		return errors.New("it wasn't started here, so it isn't turned off here")
	}
	var err error
	if u := apple(id); u != "" {
		a.letGo(id, nil)
		_, err = run(ctx, a.tools().Xcrun, "simctl", "shutdown", u)
	} else if _, no := a.robot(ctx, id); no == nil {
		_, err = a.adb(ctx, id, "emu", "kill")
	} else { // not that far yet
		a.mu.Lock()
		if c := a.procs[id]; c != nil {
			err = c.Process.Signal(os.Interrupt)
		}
		a.mu.Unlock()
	}
	if err == nil {
		a.mu.Lock()
		delete(a.ours, id)
		a.mu.Unlock()
	}
	return err
}

// Close turns off all that were started here, without waiting for it.
func (a *All) Close() {
	a.holding.Lock()
	for id, h := range a.held {
		h.end()
		delete(a.held, id)
	}
	a.holding.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	for id := range a.ours {
		if u := apple(id); u != "" {
			_ = exec.Command(a.tools().Xcrun, "simctl", "shutdown", u).Start()
		} else if c := a.procs[id]; c != nil {
			_ = c.Process.Signal(os.Interrupt)
		}
	}
}

// Look takes a picture of the screen. have is the version you show already, or "".
func (a *All) Look(ctx context.Context, id, have string) (Picture, error) {
	var b []byte
	var err error
	if u := apple(id); u != "" {
		if p, ok := a.lookHeld(ctx, id, have); ok {
			return p, nil
		}
		b, err = run(ctx, a.tools().Xcrun, "simctl", "io", u, "screenshot", "--type=jpeg", "-")
	} else {
		b, err = a.adb(ctx, id, "exec-out", "screencap") // as it is: a PNG takes the device over a second to make
	}
	if err != nil {
		return Picture{}, err
	}
	sum := sha256.Sum256(b)
	p := Picture{Version: hex.EncodeToString(sum[:8]), Touch: apple(id) == ""}
	if p.Same = p.Version == have; p.Same {
		return p, nil
	}
	if apple(id) == "" {
		var size image.Point
		if b, size = shrunk(b); b == nil {
			return Picture{}, errors.New("there is no picture yet")
		}
		a.mu.Lock()
		a.sizes[id] = size
		a.mu.Unlock()
		p.Data = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)
		return p, nil
	}
	_, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return Picture{}, errors.New("there is no picture yet")
	}
	p.Data = "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(b)
	return p, nil
}

// shrunk makes a JPEG of what screencap gives, half as wide when that is still sharp here, and says how large the screen is: four
// numbers, of which width and height come first, and then four bytes for each point.
func shrunk(b []byte) ([]byte, image.Point) {
	for from := range min(len(b), 2000) { // with more than one screen it says so first
		if len(b) < from+16 {
			break
		}
		w, h, format := int(binary.LittleEndian.Uint32(b[from:])), int(binary.LittleEndian.Uint32(b[from+4:])), binary.LittleEndian.Uint32(b[from+8:])
		if w < 1 || h < 1 || w > 10000 || h > 10000 || format != 1 || len(b)-from-w*h*4 != 16 && len(b)-from-w*h*4 != 12 {
			continue
		}
		all := &image.RGBA{Pix: b[len(b)-w*h*4:], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		if w > 1000 {
			all = half(all)
		}
		var out bytes.Buffer
		if jpeg.Encode(&out, all, &jpeg.Options{Quality: 82}) != nil {
			break
		}
		return out.Bytes(), image.Pt(w, h)
	}
	return nil, image.Point{}
}

func half(of *image.RGBA) *image.RGBA {
	w, h := of.Rect.Dx()/2, of.Rect.Dy()/2
	to := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		up, low, row := of.Pix[2*y*of.Stride:], of.Pix[(2*y+1)*of.Stride:], to.Pix[y*to.Stride:]
		for i := range w * 4 {
			k := i/4*8 + i%4
			row[i] = uint8((int(up[k]) + int(up[k+4]) + int(low[k]) + int(low[k+4])) / 4)
		}
	}
	return to
}

// Touch goes from one place to another, in parts of the screen from 0 to 1, in so many ms. The same place is a tap, or a long
// press when it takes long. iPhones have Finger.
func (a *All) Touch(ctx context.Context, id string, x, y, toX, toY float64, ms int) error {
	a.mu.Lock()
	size, ok := a.sizes[id]
	a.mu.Unlock()
	if !ok {
		return errors.New("there is no picture of it yet")
	}
	at := func(part float64, of int) string { return strconv.Itoa(int(min(max(part, 0), 1) * float64(of-1))) }
	return a.input(ctx, id, "swipe", at(x, size.X), at(y, size.Y), at(toX, size.X), at(toY, size.Y), strconv.Itoa(min(max(ms, 50), 5000)))
}

// Keys are those Press knows.
var keys = map[string]string{"home": "3", "back": "4", "apps": "187", "enter": "66", "delete": "67", "tab": "61", "up": "19", "down": "20", "left": "21", "right": "22"}

func (a *All) Press(ctx context.Context, id, key string) error {
	if apple(id) != "" {
		return a.pressApple(ctx, id, key)
	}
	k, ok := keys[key]
	if !ok {
		return fmt.Errorf("there is no key %q", key)
	}
	return a.input(ctx, id, "keyevent", k)
}

// Type types what you typed.
func (a *All) Type(ctx context.Context, id, text string) error {
	if text == "" || len(text) > 2000 {
		return errors.New("that is nothing to type, or too much")
	}
	if apple(id) != "" {
		return a.typeApple(ctx, id, text)
	}
	if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) {
		return errors.New("Android takes only plain letters, digits and signs this way")
	}
	return a.input(ctx, id, "text", quote(strings.ReplaceAll(text, " ", "%s")))
}

// quote: adb gives its words to a shell on the device.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// adb runs it for that device. When it fails the device may be gone, and another have its place.
func (a *All) adb(ctx context.Context, id string, args ...string) ([]byte, error) {
	s, err := a.robot(ctx, id)
	if err != nil {
		return nil, err
	}
	b, err := run(ctx, a.tools().ADB, append([]string{"-s", s}, args...)...)
	if err != nil {
		a.mu.Lock()
		delete(a.robots, id)
		a.mu.Unlock()
	}
	return b, err
}

func (a *All) input(ctx context.Context, id string, args ...string) error {
	_, err := a.adb(ctx, id, "shell", "input "+strings.Join(args, " "))
	return err
}

// Link opens an address on it, also one of an app there.
func (a *All) Link(ctx context.Context, id, to string) error {
	to = strings.TrimSpace(to)
	if !strings.Contains(to, ":") || strings.HasPrefix(to, "localhost:") {
		to = map[bool]string{true: "http://", false: "https://"}[strings.HasPrefix(to, "localhost")] + to
	}
	u, err := url.Parse(to)
	if err != nil || u.Scheme == "" || u.Scheme == "file" || strings.HasPrefix(u.Scheme, "http") && u.Host == "" || strings.ContainsAny(to, " \t\n") || strings.HasPrefix(to, "-") {
		return errors.New("that isn't an address")
	}
	if d := apple(id); d != "" {
		_, err = run(ctx, a.tools().Xcrun, "simctl", "openurl", d, to)
		return err
	}
	_, err = a.adb(ctx, id, "shell", "am start -a android.intent.action.VIEW -d "+quote(to))
	return err
}

// Dark makes it dark or light.
func (a *All) Dark(ctx context.Context, id string, dark bool) error {
	if d := apple(id); d != "" {
		_, err := run(ctx, a.tools().Xcrun, "simctl", "ui", d, "appearance", map[bool]string{true: "dark", false: "light"}[dark])
		return err
	}
	_, err := a.adb(ctx, id, "shell", "cmd uimode night "+map[bool]string{true: "yes", false: "no"}[dark])
	return err
}

// Window opens Apple's own window for one too. By itself that turns the device off when it is closed or quit, also while you use it
// here. Told so at its start it leaves it on, without a change to the user's settings. One that is open already can't be told.
func (a *All) Window(ctx context.Context, id string) error {
	d := apple(id)
	if d == "" {
		return errors.New("this one is used right here")
	}
	_, err := run(ctx, a.tools().Open, "-a", "Simulator", "--args", "-CurrentDeviceUDID", d, "-DetachOnWindowClose", "YES", "-DetachOnAppQuit", "YES")
	return err
}
