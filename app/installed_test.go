package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestInstalled starts a packaged app, in a window of its own, and sees it open a file.
// PAIR_STUDIO names the program. Without it there is nothing to test.
func TestInstalled(t *testing.T) {
	program, named := os.LookupEnv("PAIR_STUDIO")
	if !named {
		t.Skip("PAIR_STUDIO names no packaged app")
	}
	data, err := os.ReadFile("../web/dialogs.pair")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file, kept := filepath.Join(dir, "a file.pair"), filepath.Join(dir, "settings.json")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	app := exec.Command(program, file)
	app.Env = append(os.Environ(), "PAIR_STUDIO_SETTINGS="+kept)
	app.Stdout, app.Stderr = &said, &said
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- app.Wait() }()
	late := time.After(90 * time.Second)
	for !slices.Contains(loadSettings(kept).Recent, file) { // the last thing it does to open one
		select {
		case err := <-ended:
			t.Fatalf("it ended by itself (%v) and said:\n%s", err, said.String())
		case <-late:
			app.Process.Kill()
			<-ended
			t.Fatalf("it did not open the file (it draws and opens nothing while its window is covered), and said:\n%s", said.String())
		case <-time.After(100 * time.Millisecond):
		}
	}
	app.Process.Kill()
	<-ended
}
