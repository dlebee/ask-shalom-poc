package desktop

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
#include <string.h>
#import <AppKit/AppKit.h>

// Name and path of each running program with a place in the Dock, one after the other on lines.
static char *open_apps(void) {
	@autoreleasepool {
		NSMutableString *s = [NSMutableString new];
		for (NSRunningApplication *a in NSWorkspace.sharedWorkspace.runningApplications)
			if (a.activationPolicy == NSApplicationActivationPolicyRegular && a.localizedName && a.bundleURL.path)
				[s appendFormat:@"%@\n%@\n", a.localizedName, a.bundleURL.path];
		return strdup(s.UTF8String);
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

// This is the one of this Mac.
func This() Desktop { return Desktop{Open: running, Installed: installed, Front: front} }

func running() (out []App) {
	c := C.open_apps()
	defer C.free(unsafe.Pointer(c))
	l := strings.Split(C.GoString(c), "\n")
	for i := 0; i+1 < len(l); i += 2 {
		out = append(out, App{l[i], l[i+1]})
	}
	return out
}

func installed() (out []App) {
	home, _ := os.UserHomeDir()
	for _, dir := range []string{"/Applications", "/Applications/Utilities", filepath.Join(home, "Applications"), "/System/Applications", "/System/Applications/Utilities"} {
		found, _ := filepath.Glob(filepath.Join(dir, "*.app"))
		for _, p := range found {
			out = append(out, App{strings.TrimSuffix(filepath.Base(p), ".app"), p})
		}
	}
	return append(out, App{"Finder", "/System/Library/CoreServices/Finder.app"})
}

// Reveal shows a file or folder in the Finder, selected.
func Reveal(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "/usr/bin/open", "-R", path).Run() != nil {
		return errors.New("the Finder can't show that")
	}
	return nil
}

// front goes by open: macOS lets that bring another program forward also while this one is in the back, and it brings back a
// window that was put away.
func front(a App) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "/usr/bin/open", a.Path).Run() != nil {
		return errors.New(a.Name + " can't be opened")
	}
	return nil
}
