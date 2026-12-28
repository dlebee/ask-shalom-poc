package localvoice

/*
#cgo LDFLAGS: -framework CoreML
#include <stdlib.h>
#include "coreml_darwin.h"
*/
import "C"

import (
	"errors"
	"unsafe"
)

// coreML is one compiled Core ML model.
type coreML struct{ m unsafe.Pointer }

func loadCoreML(path string) (*coreML, error) {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	var why *C.char
	m := C.shalom_ml_load(p, &why)
	if m == nil {
		defer C.free(unsafe.Pointer(why))
		return nil, errors.New(C.GoString(why))
	}
	return &coreML{m}, nil
}

func (c *coreML) close() { C.shalom_ml_free(c.m) }

func (c *coreML) run(a []float32, aDims []int32, b []float32, bDims []int32, outLen int) ([]float32, error) {
	out := make([]float32, outLen)
	var bp *C.float
	var bd *C.int
	if len(b) > 0 {
		bp, bd = (*C.float)(unsafe.Pointer(&b[0])), (*C.int)(unsafe.Pointer(&bDims[0]))
	}
	if C.shalom_ml_run(c.m, (*C.float)(unsafe.Pointer(&a[0])), (*C.int)(unsafe.Pointer(&aDims[0])), C.int(len(aDims)),
		bp, bd, C.int(len(bDims)), (*C.float)(unsafe.Pointer(&out[0])), C.int(outLen)) != 0 {
		return nil, errors.New("the voice model failed")
	}
	return out, nil
}
