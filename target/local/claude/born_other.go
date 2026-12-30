//go:build !darwin

package claude

import "os"

// born: when a file was made isn't told everywhere. When it was last written puts a fork after a session that is done.
func born(st os.FileInfo) int64 { return st.ModTime().UnixNano() }
