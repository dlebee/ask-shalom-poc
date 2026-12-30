package presence

import "time"

// Elsewhere: nobody was at this computer for a while, or they are talking to somebody through it. On a call with Shalom
// they are there: that needs no hands, and it is what has the microphone.
func Elsewhere(onCall bool) bool { return !onCall && (QuietFor() > 5*time.Minute || MicInUse()) }
