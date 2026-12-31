package simulator

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/simulator/hand"
)

// held is an Apple simulator that is seen and touched through a program of its own, see package hand.
type held struct {
	cmd     *exec.Cmd
	writing sync.Mutex
	in      io.WriteCloser
	looking sync.Mutex
	out     *bufio.Reader
	idle    *time.Timer
}

const (
	unused = time.Minute      // it is let go when nobody looks for so long
	again  = 10 * time.Second // and tried again so long after it didn't work
)

var errHand = errors.New("this Xcode lets only its own window tap and type. Open that")

// hold gives the one of a device, and starts it when needed.
func (a *All) hold(ctx context.Context, id string) (*held, error) {
	a.holding.Lock()
	defer a.holding.Unlock()
	if h := a.held[id]; h != nil {
		h.idle.Reset(unused)
		return h, nil
	}
	if t := a.tools(); len(t.Hand) > 0 && time.Since(a.without[id]) > again {
		xcode, err := run(ctx, t.XcodeSelect, "-p")
		if err != nil {
			return nil, err
		}
		h, err := start(append(slices.Clone(t.Hand), hand.Command, apple(id), strings.TrimSpace(string(xcode))))
		if err == nil {
			h.idle = time.AfterFunc(unused, func() { a.letGo(id, h) })
			a.held[id] = h
			return h, nil
		}
		a.without[id] = time.Now()
	}
	return nil, errHand
}

// letGo ends it. The next use starts another.
func (a *All) letGo(id string, h *held) {
	a.holding.Lock()
	defer a.holding.Unlock()
	if h == nil {
		h = a.held[id]
	}
	if h == nil || a.held[id] != h {
		return
	}
	h.idle.Stop()
	delete(a.held, id)
	h.end()
}

func start(command []string) (*held, error) {
	h := &held{cmd: exec.Command(command[0], command[1:]...)}
	var said tail
	h.cmd.Stderr = &said
	var err error
	if h.in, err = h.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := h.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	h.out = bufio.NewReaderSize(out, 1<<16)
	if err := h.cmd.Start(); err != nil {
		return nil, err
	}
	stuck := time.AfterFunc(10*time.Second, func() { _ = h.cmd.Process.Kill() })
	l, err := h.out.ReadString('\n')
	stuck.Stop()
	if l = strings.TrimSpace(l); err != nil || l != "ready" {
		h.end()
		return nil, errors.New(strings.TrimPrefix(l, "error ") + said.last())
	}
	return h, nil
}

func (h *held) end() {
	_ = h.in.Close()
	kill := time.AfterFunc(2*time.Second, func() { _ = h.cmd.Process.Kill() })
	go func() { _ = h.cmd.Wait(); kill.Stop() }()
}

func (h *held) say(lines string) error {
	h.writing.Lock()
	defer h.writing.Unlock()
	_, err := io.WriteString(h.in, lines)
	return err
}

var errNoPicture = errors.New("there is no picture yet")

// look waits a moment for another picture than have.
func (h *held) look(have string) (Picture, error) {
	h.looking.Lock()
	defer h.looking.Unlock()
	stuck := time.AfterFunc(5*time.Second, func() { _ = h.cmd.Process.Kill() })
	defer stuck.Stop()
	if err := h.say("look " + have + "\n"); err != nil {
		return Picture{}, err
	}
	l, err := h.out.ReadString('\n')
	if err != nil {
		return Picture{}, err
	}
	switch f := strings.Fields(l); {
	case len(f) == 1 && f[0] == "same":
		return Picture{Version: have, Same: true, Touch: true}, nil
	case len(f) == 3 && f[0] == "picture":
		n, err := strconv.Atoi(f[2])
		if err != nil || n < 1 || n > 50<<20 {
			return Picture{}, errors.New("its picture can't be read")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(h.out, b); err != nil {
			return Picture{}, err
		}
		return Picture{Data: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b), Version: f[1], Touch: true}, nil
	case len(f) > 1 && f[0] == "error":
		return Picture{}, errNoPicture
	}
	return Picture{}, errors.New("its picture can't be read")
}

// lookHeld is false when it has to be looked at another way.
func (a *All) lookHeld(ctx context.Context, id, have string) (Picture, bool) {
	if len(have) > 40 || strings.ContainsAny(have, " \r\n") {
		have = ""
	}
	h, err := a.hold(ctx, id)
	if err != nil {
		return Picture{}, false
	}
	p, err := h.look(have)
	if err == nil {
		return p, true
	}
	a.letGo(id, h) // it broke, or the device was turned off and on
	return Picture{}, false
}

// tell does something on an Apple one.
func (a *All) tell(ctx context.Context, id, lines string) error {
	h, err := a.hold(ctx, id)
	if err != nil {
		return err
	}
	if err = h.say(lines); err != nil {
		a.letGo(id, h)
	}
	return err
}

// Finger puts a finger on an iPhone (down), moves it, or takes it off (up), in parts of the screen from 0 to 1. So what you
// drag follows you. Androids have Touch.
func (a *All) Finger(ctx context.Context, id, how string, x, y float64) error {
	if apple(id) == "" || how != "down" && how != "move" && how != "up" {
		return errors.New("that isn't something a finger does here")
	}
	return a.tell(ctx, id, fmt.Sprintf("%s %.5f %.5f\n", how, min(max(x, 0), 1), min(max(y, 0), 1)))
}

// appleKeys are the numbers of the keys of Press on a USB keyboard.
var appleKeys = map[string]int{"enter": 0x28, "back": 0x29, "delete": 0x2A, "tab": 0x2B, "right": 0x4F, "left": 0x50, "down": 0x51, "up": 0x52}

func (a *All) pressApple(ctx context.Context, id, key string) error {
	if key == "home" || key == "lock" {
		return a.tell(ctx, id, key+"\n")
	}
	k, ok := appleKeys[key]
	if !ok {
		return fmt.Errorf("there is no key %q", key)
	}
	return a.tell(ctx, id, fmt.Sprintf("key 0 %d\n", k))
}

// strokes are the keys of an American keyboard that write a text, or false when it has none for something in it.
func strokes(text string) (string, bool) {
	const plain, shifted = "1234567890\n\x1b\b\t -=[]\\\x00;'`,./", "!@#$%^&*()\x00\x00\x00\x00\x00_+{}|\x00:\"~<>?"
	var s strings.Builder
	for _, r := range text {
		shift, k := 0, 0
		switch {
		case r >= 'a' && r <= 'z':
			k = 4 + int(r-'a')
		case r >= 'A' && r <= 'Z':
			shift, k = 1, 4+int(r-'A')
		case r == 0 || r == '\b' || r == 0x1b:
			return "", false
		default:
			if i := strings.IndexRune(plain, r); i >= 0 {
				k = 0x1E + i
			} else if i := strings.IndexRune(shifted, r); i >= 0 {
				shift, k = 1, 0x1E+i
			} else {
				return "", false
			}
		}
		fmt.Fprintf(&s, "key %d %d\n", shift, k)
	}
	return s.String(), true
}

// typeApple types it, and pastes what no key is there for, like é.
func (a *All) typeApple(ctx context.Context, id, text string) error {
	if s, ok := strokes(text); ok {
		return a.tell(ctx, id, s)
	}
	c := exec.CommandContext(ctx, a.tools().Xcrun, "simctl", "pbcopy", apple(id))
	c.Stdin, c.Env = strings.NewReader(text), append(os.Environ(), "LC_ALL=en_US.UTF-8")
	if err := c.Run(); err != nil {
		return err
	}
	return a.tell(ctx, id, fmt.Sprintf("key 2 %d\n", 4+'v'-'a'))
}
