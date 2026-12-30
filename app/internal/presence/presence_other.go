//go:build !darwin

// Package presence tells whether the user is there to be spoken to.
package presence

import "time"

func QuietFor() time.Duration { return 0 }
func MicInUse() bool          { return false }
