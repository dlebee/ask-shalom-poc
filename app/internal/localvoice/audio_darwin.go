package localvoice

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AVFoundation -framework Foundation
#include <stdlib.h>
#include "audio_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"
	"unsafe"
)

const micOff = "The microphone is off for Ask Shalom. Turn it on in System Settings › Privacy & Security › Microphone, then open the app again."

func micProblem() string {
	if s := C.shalom_mic_status(); s == 1 || s == 2 { // restricted, denied
		return micOff
	}
	return ""
}

// engine is the one running capture. Speech is played through the same engine, whose voice
// processing takes our own voice out of what the microphone hears.
var engine struct {
	sync.Mutex
	on     bool
	frames chan []float32
	rest   []float32
	played chan struct{}
	clip   C.int // which one played is about: a stopped clip reports late
}

type mic struct {
	raw  bool
	lock string
}

func (m mic) Open(ctx context.Context) (<-chan []float32, error) {
	if C.shalom_mic_allow() == 0 { // asks the first time, and waits for the answer
		return nil, errors.New(micOff)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	engine.Lock()
	defer engine.Unlock()
	if engine.on {
		return nil, errors.New("the microphone is already in use here")
	}
	free, err := alone(m.lock)
	if err != nil {
		return nil, err
	}
	ch := make(chan []float32, 1500) // 30 s, for while a sentence is being transcribed
	engine.on, engine.frames, engine.rest = true, ch, nil
	raw := C.int(0)
	if m.raw {
		raw = 1
	}
	if e := C.shalom_engine_start(raw); e != nil {
		defer C.free(unsafe.Pointer(e))
		engine.on, engine.frames = false, nil
		free()
		return nil, errors.New("can't use the microphone: " + C.GoString(e))
	}
	context.AfterFunc(ctx, func() {
		C.shalom_engine_stop()
		defer free()
		engine.Lock()
		defer engine.Unlock()
		engine.on, engine.frames = false, nil
		if engine.played != nil {
			close(engine.played)
			engine.played = nil
		}
		close(ch)
	})
	return ch, nil
}

//export shalomHeard
func shalomHeard(p *C.float, n C.int) {
	in := unsafe.Slice((*float32)(unsafe.Pointer(p)), int(n))
	engine.Lock()
	defer engine.Unlock()
	if engine.frames == nil {
		return
	}
	engine.rest = append(engine.rest, in...)
	for len(engine.rest) >= frameLen {
		f := append([]float32(nil), engine.rest[:frameLen]...)
		engine.rest = engine.rest[frameLen:]
		select {
		case engine.frames <- f:
		default: // nobody has read for 30 s
		}
	}
}

//export shalomPlayed
func shalomPlayed(clip C.int) {
	engine.Lock()
	defer engine.Unlock()
	if engine.played != nil && clip == engine.clip {
		close(engine.played)
		engine.played = nil
	}
}

type speakers struct{}

func (speakers) Play(ctx context.Context, wav string) error {
	engine.Lock()
	if !engine.on {
		engine.Unlock()
		return errors.Join(ctx.Err(), exec.CommandContext(ctx, "/usr/bin/afplay", wav).Run())
	}
	done := make(chan struct{})
	engine.played = done
	engine.clip++
	clip := engine.clip
	engine.Unlock()
	path := C.CString(wav)
	defer C.free(unsafe.Pointer(path))
	if C.shalom_play(path, clip) == 0 {
		return errors.New("can't play the answer")
	}
	select {
	case <-done:
	case <-ctx.Done():
		engine.Lock()
		engine.played = nil
		engine.Unlock()
		C.shalom_play_stop()
	}
	return ctx.Err()
}

// said collects what shalom_say renders, by request.
var said struct {
	sync.Mutex
	id   C.int
	reqs map[C.int]*rendering
}

type rendering struct {
	samples []float32
	rate    int
	done    chan struct{}
}

//export shalomSaid
func shalomSaid(id C.int, p *C.float, n, rate C.int) {
	said.Lock()
	defer said.Unlock()
	r := said.reqs[id]
	if r == nil {
		return
	}
	if n == 0 {
		close(r.done)
		delete(said.reqs, id)
		return
	}
	r.samples, r.rate = append(r.samples, unsafe.Slice((*float32)(unsafe.Pointer(p)), int(n))...), int(rate)
}

// render makes text into sound with the system's synthesizer, kept in this process.
func render(ctx context.Context, text string, speed float64) ([]float32, int, error) {
	r := &rendering{done: make(chan struct{})}
	said.Lock()
	if said.reqs == nil {
		said.reqs = map[C.int]*rendering{}
	}
	said.id++
	id := said.id
	said.reqs[id] = r
	said.Unlock()
	c := C.CString(text)
	defer C.free(unsafe.Pointer(c))
	C.shalom_say(c, id, C.float(speed))
	var err error
	select {
	case <-r.done:
		if len(r.samples) == 0 {
			return nil, 0, errNoSynth
		}
		return r.samples, r.rate, nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(4 * time.Second):
		err = errNoSynth
	}
	said.Lock()
	delete(said.reqs, id)
	said.Unlock()
	return nil, 0, err
}

// mainLoop runs the main thread's run loop where no app does: tests.
func mainLoop() { C.shalom_main_loop() }
