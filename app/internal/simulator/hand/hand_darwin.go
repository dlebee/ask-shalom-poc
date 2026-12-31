//go:build darwin && cgo

package hand

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework CoreGraphics -framework CoreImage -framework IOSurface -framework ImageIO
#include <stdlib.h>
int handRun(const char *udid, const char *xcode);
*/
import "C"
import "unsafe"

// Run holds the simulator with that UDID until its input ends. xcode is what xcode-select -p says.
func Run(udid, xcode string) int {
	u, x := C.CString(udid), C.CString(xcode)
	defer C.free(unsafe.Pointer(u))
	defer C.free(unsafe.Pointer(x))
	return int(C.handRun(u, x))
}
