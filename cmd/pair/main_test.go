package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leaanthony/pair"
)

// TestUnpackErrorIsQuoted checks that a name from a file cannot send control
// codes to the terminal when its output file already exists.
func TestUnpackErrorIsQuoted(t *testing.T) {
	im := pair.Image{Name: "a\x1b[31m\nb", W: 1, H: 1, Pix: [][]byte{{1, 2, 3, 255}}}
	b, err := pair.Encode([]string{"light"}, []pair.Image{im, im})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "x.pair")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	err = unpack([]string{"-d", filepath.Join(dir, "out"), path})
	if err == nil {
		t.Fatal("the second image replaced the first")
	}
	if s := err.Error(); strings.ContainsAny(s, "\x1b\n") || !strings.Contains(s, `a\x1b[31m\nb.light.png`) {
		t.Errorf("name is not quoted: %q", s)
	}
}
