//go:build !(gc.rc && tinygo.unwind.setjmp)

package task

import "unsafe"

type gcData struct{}

func (gcd *gcData) swap() {
}

// RCFrames is nil: frames that hold references return normally on a panic.
func RCFrames() unsafe.Pointer { return nil }

func SetRCFrames(f unsafe.Pointer) {}
