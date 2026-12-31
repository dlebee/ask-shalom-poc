//go:build !server && cgo

package browser

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework WebKit
#include <stdlib.h>
#include "browser_darwin.h"
*/
import "C"

import (
	"sync"
	"unsafe"
)

// Whose view it is, for what comes from there.
var owners sync.Map // int -> *Browser

type native struct{ n C.int }

func open(window unsafe.Pointer, n, store int, b *Browser) (view, error) {
	if window == nil {
		return nil, ErrNone
	}
	owners.Store(n, b)
	C.pageOpen(window, C.int(n), C.int(store))
	return native{C.int(n)}, nil
}

func (v native) load(url string) {
	s := C.CString(url)
	defer C.free(unsafe.Pointer(s))
	C.pageLoad(v.n, s)
}

func (v native) do(what string) { C.pageDo(v.n, C.char(what[0])) } // back, forward, reload, stop

func (v native) place(p Place) {
	C.pagePlace(v.n, C.double(p.X), C.double(p.Y), C.double(p.Width), C.double(p.Height), C.double(p.Across), C.double(p.Down))
}

func (v native) hide() { C.pageHide(v.n) }

func (v native) close() {
	owners.Delete(int(v.n))
	C.pageClose(v.n)
}

func heard(n C.int, change func(*State)) {
	if b, ok := owners.Load(int(n)); ok {
		b.(*Browser).heard(int(n), change)
	}
}

//export pageMay
func pageMay(url *C.char, part C.int) C.int {
	if may(C.GoString(url), part != 0) {
		return 1
	}
	return 0
}

//export pageStands
func pageStands(n C.int, url, title *C.char, loading, back, forward C.int) {
	u, t := C.GoString(url), C.GoString(title)
	heard(n, func(s *State) {
		s.URL, s.Title, s.Loading, s.Back, s.Forward = u, t, loading != 0, back != 0, forward != 0
	})
}

//export pageFailed
func pageFailed(n C.int, why *C.char) {
	w := C.GoString(why)
	heard(n, func(s *State) { s.Error = w })
}
