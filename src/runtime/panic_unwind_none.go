//go:build tinygo.unwind.none

package runtime

//go:noheap
func startUnwind(frame *deferFrame) bool {
	return false
}

//go:noheap
func clearPanicReplay() {
}

func rewindPanic() bool {
	return false
}

func pauseUnwind() bool { return false }

func resumeUnwind(bool) {}
