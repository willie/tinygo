//go:build tinygo.unwind.explicit || tinygo.unwind.asyncify

package runtime

func unwindPending() bool {
	return getUnwindSignal()
}

// pauseUnwind clears a pending unwind, so that code can run during it, and
// reports whether there was one. resumeUnwind restores it.
func pauseUnwind() bool {
	unwinding := getUnwindSignal()
	setUnwindSignal(false)
	return unwinding
}

func resumeUnwind(unwinding bool) {
	setUnwindSignal(unwinding)
}

func clearUnwind() {
	setUnwindSignal(false)
	frame := currentDeferFrame()
	if frame != nil {
		frame.PanicState &^= panicUnwinding
	}
}
