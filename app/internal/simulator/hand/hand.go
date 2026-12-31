// Package hand holds one of Apple's simulators: it sees its screen as it changes, and touches and types on it. Apple gives no
// tool for that, so it uses the parts Apple's own Simulator is made of. They are not documented and can change with any Xcode.
// So this runs as a program of its own, which may fail without harm, and who starts it must be able to do without.
//
// It is asked on its input, a line each, and answers on its output:
//
//	(at the start)      ready, or error WHY
//	look VERSION        waits up to a second for another picture than that: picture VERSION BYTES and the JPEG, same, or error WHY
//	down|move|up X Y    a finger, in parts of the screen from 0 to 1. No answer.
//	key SHIFT CODE      a key of a keyboard, by its number in the USB tables: 0 alone, 1 with Shift, 2 with Command. No answer.
//	home, lock          No answer.
package hand

// Command is the first argument that makes the app be this.
const Command = "hold-simulator"
