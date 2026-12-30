package claude

import (
	"os"
	"syscall"
)

// born is when a file was made, ns.
func born(st os.FileInfo) int64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Birthtimespec.Nano()
	}
	return st.ModTime().UnixNano()
}
