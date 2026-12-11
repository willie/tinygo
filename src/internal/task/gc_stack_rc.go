//go:build gc.rc && tinygo.unwind.setjmp

package task

import "unsafe"

// rcFrames links the frames of the running goroutine that hold references,
// for -gc=rc. A panic or Goexit releases the frames it skips.
var rcFrames unsafe.Pointer

type gcData struct {
	rcFrames unsafe.Pointer
}

// swap exchanges the frames of the running goroutine with those in gcd.
func (gcd *gcData) swap() {
	gcd.rcFrames, rcFrames = rcFrames, gcd.rcFrames
}

// RCFrames returns the innermost frame of the running goroutine that holds
// references.
func RCFrames() unsafe.Pointer { return rcFrames }

func SetRCFrames(f unsafe.Pointer) { rcFrames = f }
