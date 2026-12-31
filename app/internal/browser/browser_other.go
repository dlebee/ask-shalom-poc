//go:build !darwin || server || !cgo

package browser

import "unsafe"

func open(unsafe.Pointer, int, int, *Browser) (view, error) { return nil, ErrNone }
