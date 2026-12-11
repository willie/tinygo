//go:build !gc.rc

package task

import "unsafe"

type gcData struct{}

func (gcd *gcData) swap() {
}

// RCFrames is nil without -gc=rc.
func RCFrames() unsafe.Pointer { return nil }

func SetRCFrames(f unsafe.Pointer) {}
