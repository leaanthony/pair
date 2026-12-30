package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// crash is the name of the setting that has this program crash, or just end: first how, and then
// the settings.
const crash = "PAIR_STUDIO_CRASH"

func crashes(how, settings string) {
	caught := noteCrashes(settings, func() { fmt.Println("tidied up") })
	switch how {
	case "caught":
		caught(&application.PanicDetails{Error: errors.New("a mistake"), Time: time.Now(), FullStackTrace: "in crashes"})
	case "not at all":
		os.Exit(2)
	}
	go func() { panic("a mistake") }()
	select {}
}

// Whoever finds the app gone finds out why as well.
func TestNoteCrashes(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "PAIR Studio", "settings.json")
	noted := func() string {
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(settings), "crash.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	run := func(how, settings string) string {
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), crash+"="+how+": "+settings)
		out, err := c.CombinedOutput()
		if code := new(exec.ExitError); !errors.As(err, &code) || code.ExitCode() != 2 {
			t.Fatalf("%s: it ended with %v and said %s", how, err, out)
		}
		return string(out)
	}
	for i, how := range []string{"caught", "loose"} {
		if said := run(how, settings); !strings.Contains(said, "a mistake") || !strings.Contains(said, "crashes") || strings.Contains(said, "tidied up") != (how == "caught") {
			t.Errorf("%s: it said %s", how, said)
		}
		if is := noted(); strings.Count(is, "PAIR Studio "+version+", ") != i+1 || strings.Count(is, "panic: a mistake") != i+1 || !strings.Contains(is, "crashes") {
			t.Errorf("%s: noted down is %s", how, is)
		}
	}
	if err := os.Truncate(filepath.Join(filepath.Dir(settings), "crash.txt"), 0); err != nil {
		t.Fatal(err)
	}
	run("not at all", settings)
	run("caught", settings)
	if is := noted(); strings.Count(is, "started") != 1 || strings.Count(is, "panic: a mistake") != 1 {
		t.Errorf("the start before is still there: %s", is)
	}
	run("caught", "")
}
