//go:build gc.rc

package task

import "unsafe"

// rcFrames links the frames of the running goroutine that hold references,
// for -gc=rc. A panic or Goexit releases the frames it skips.
var rcFrames unsafe.Pointer

// rcCalls counts the finalizers and cleanups that the running goroutine runs.
var rcCalls int

type gcData struct {
	rcFrames  unsafe.Pointer
	rcCalls   int
	rcDead    uintptr // not counted, as it links through the count word
	rcFreeing bool
}

// swap exchanges the state of the running goroutine with that in gcd.
func (gcd *gcData) swap() {
	gcd.rcFrames, rcFrames = rcFrames, gcd.rcFrames
	gcd.rcCalls, rcCalls = rcCalls, gcd.rcCalls
	runtime_rcSwapDrain(&gcd.rcDead, &gcd.rcFreeing)
}

//go:linkname runtime_rcSwapDrain runtime.rcSwapDrain
func runtime_rcSwapDrain(dead *uintptr, freeing *bool)

// RCFrames returns the innermost frame of the running goroutine that holds
// references.
func RCFrames() unsafe.Pointer { return rcFrames }

func SetRCFrames(f unsafe.Pointer) { rcFrames = f }

func RCCalls() int { return rcCalls }

func SetRCCalls(n int) { rcCalls = n }
