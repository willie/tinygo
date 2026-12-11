package transform_test

import (
	"testing"

	"github.com/tinygo-org/tinygo/transform"
	"tinygo.org/x/go-llvm"
)

func TestReferenceCounts(t *testing.T) {
	t.Parallel()
	testTransform(t, "testdata/rc", func(mod llvm.Module) {
		for _, err := range transform.InsertReferenceCounts(mod) {
			t.Error(err)
		}
	})
}

func TestReferenceCountFrames(t *testing.T) {
	t.Parallel()
	testTransform(t, "testdata/rc-frames", func(mod llvm.Module) {
		for _, err := range transform.InsertReferenceCounts(mod) {
			t.Error(err)
		}
	})
}
