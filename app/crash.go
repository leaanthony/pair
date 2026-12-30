package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ends stops the app at once, after a crash.
var ends = func() { os.Exit(2) }

// noteCrashes has a file say why the app crashed, as nobody sees what it prints. It is beside the
// settings, and nowhere if they are. What it returns is for a crash that Wails has caught, and
// has tidy done before the end.
func noteCrashes(settings string, tidy func()) func(*application.PanicDetails) {
	out := io.Writer(os.Stderr)
	if settings != "" {
		path, how := filepath.Join(filepath.Dir(settings), "crash.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND
		if is, _ := os.ReadFile(path); bytes.Count(is, []byte{10}) < 2 || len(is) > 1<<20 { // the last start had no crash, or there were enough
			how |= os.O_TRUNC
		}
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if f, err := os.OpenFile(path, how, 0o644); err == nil {
			fmt.Fprintf(f, "PAIR Studio %s, %s/%s, started %s\n", version, runtime.GOOS, runtime.GOARCH, time.Now().Format(time.DateTime))
			_ = debug.SetCrashOutput(f, debug.CrashOptions{})
			out = io.MultiWriter(out, f)
		}
	}
	return func(d *application.PanicDetails) {
		fmt.Fprintf(out, "%s: panic: %v\n\n%s\n", d.Time.Format(time.DateTime), d.Error, d.FullStackTrace)
		tidy()
		ends()
	}
}
