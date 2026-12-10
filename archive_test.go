package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tinygo-org/tinygo/builder"
)

// TestCArchive links a Go library into a C program with the system C compiler.
func TestCArchive(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("buildmode c-archive is only supported on darwin")
	}
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler:", err)
	}
	want, err := os.ReadFile("testdata/c-archive/out.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range []string{"0", "2"} {
		t.Run("opt="+opt, func(t *testing.T) {
			t.Parallel()
			options := optionsFromTarget("", sema)
			options.BuildMode = "c-archive"
			options.Opt = opt
			options.GC = "rc"
			options.Scheduler = "none"
			options.Tags = []string{"rcdebug"}
			config, err := builder.NewConfig(&options)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			archive := filepath.Join(dir, "libgo.a")
			if err := Build("./testdata/c-archive/", archive, config); err != nil {
				t.Fatal(err)
			}
			program := filepath.Join(dir, "main")
			if out, err := exec.Command(cc, "-O2", "-Wall", "-Werror", "-I", dir, "-o", program, "testdata/c-archive/c/main.c", archive).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got, err := exec.Command(program).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, got)
			}
			if string(got) != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
