package document

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A file saved again keeps its tags and the day it was made.
func TestWriteKeepsTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "días de más.pair")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	const tags = "com.apple.metadata:_kMDItemUserTags"
	if out, err := exec.Command("xattr", "-w", tags, "mine", path).CombinedOutput(); err != nil {
		t.Skipf("%v: %s", err, out)
	}
	day := time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, day, day); err != nil { // which takes the day it was made back too
		t.Fatal(err)
	}
	if err := Write(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Errorf("it holds %q", b)
	}
	if out, _ := exec.Command("xattr", "-p", tags, path).Output(); strings.TrimSpace(string(out)) != "mine" {
		t.Errorf("its tags are %q", out)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	made := st.Sys().(*syscall.Stat_t).Birthtimespec
	if !time.Unix(made.Unix()).Equal(day) {
		t.Errorf("it was made on %v", time.Unix(made.Unix()))
	}
	if time.Since(st.ModTime()) > time.Minute {
		t.Errorf("it was changed on %v", st.ModTime())
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}
