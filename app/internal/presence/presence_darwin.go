// Package presence tells whether the user is there to be spoken to.
package presence

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreAudio
#include <ApplicationServices/ApplicationServices.h>
#include <CoreAudio/CoreAudio.h>

static double quiet_for(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGAnyInputEventType);
}

static int mic_in_use(void) {
	AudioObjectPropertyAddress a = {kAudioHardwarePropertyDefaultInputDevice, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
	AudioDeviceID dev = kAudioObjectUnknown;
	UInt32 size = sizeof dev, on = 0;
	if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, &dev) || dev == kAudioObjectUnknown) return 0;
	a.mSelector = kAudioDevicePropertyDeviceIsRunningSomewhere;
	size = sizeof on;
	return !AudioObjectGetPropertyData(dev, &a, 0, NULL, &size, &on) && on;
}
*/
import "C"

import "time"

// QuietFor is how long nobody touched the keyboard, mouse or trackpad.
func QuietFor() time.Duration { return time.Duration(float64(C.quiet_for()) * float64(time.Second)) }

// MicInUse: some program listens to the microphone, such as in a meeting.
func MicInUse() bool { return C.mic_in_use() != 0 }
