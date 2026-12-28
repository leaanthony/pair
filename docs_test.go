package pair

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leaanthony/pair/internal/speccheck"
)

// checkSpec decodes b with the decoder written from the specification.
func checkSpec(t *testing.T, b []byte, want []Image) {
	t.Helper()
	_, got, err := speccheck.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%d images, want %d", len(got), len(want))
	}
	for i, im := range want {
		g := got[i]
		if g.Name != im.Name || g.W != im.W || g.H != im.H {
			t.Fatalf("image %d: wrong name or size", i)
		}
		for m := range im.Pix {
			if !bytes.Equal(g.Pix[m], im.Pix[m]) {
				t.Fatalf("image %d mode %d differs", i, m)
			}
		}
	}
}

// TestSpecification runs the independent decoder on real files of both kinds.
func TestSpecification(t *testing.T) {
	t.Run("indexed", func(t *testing.T) {
		t.Parallel()
		d := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
		b, err := Encode(both, d)
		if err != nil {
			t.Fatal(err)
		}
		checkSpec(t, b, d)
	})
	t.Run("direct", func(t *testing.T) {
		t.Parallel()
		d := fixture(t, "photo", []string{"hero"}, both)
		b, err := Encode(both, d)
		if err != nil {
			t.Fatal(err)
		}
		if !inspect(t, b).Direct {
			t.Fatal("expected a direct file")
		}
		checkSpec(t, b, d)
	})
}

// TestSpecExample checks that the example in the specification is what the
// encoder produces, and that both decoders read it.
func TestSpecExample(t *testing.T) {
	page, err := os.ReadFile("docs/specification.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(page), "## Worked example")
	_, rest, _ = strings.Cut(rest, "```text\n")
	dump, _, _ := strings.Cut(rest, "```")
	want, err := hex.DecodeString(strings.Join(strings.Fields(dump), ""))
	if err != nil || len(want) == 0 {
		t.Fatalf("no example found: %v", err)
	}
	const W, K = "\xff\xff\xff\xff", "\x00\x00\x00\xff"
	images := []Image{
		{Name: "a", W: 4, H: 2, Pix: [][]byte{[]byte(W + W + K + W + W + W + W + W), []byte(K + K + W + K + K + K + K + K)}},
		{Name: "b", W: 4, H: 2, Pix: [][]byte{[]byte(W + W + K + W + W + K + W + W), []byte(K + K + W + K + K + W + K + K)}},
	}
	if got := roundTrip(t, both, images); !bytes.Equal(got, want) {
		t.Errorf("the encoder gives\n% x\nbut the specification shows\n% x", got, want)
	}
	checkSpec(t, want, images)
}

// TestSpecClips checks that the examples of clips in the specification follow the rule.
func TestSpecClips(t *testing.T) {
	page, err := os.ReadFile("docs/specification.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(page), "## Clips")
	rest, _, _ = strings.Cut(rest, "## Checks and limits")
	good, bad, _ := strings.Cut(rest, "### Rules for a clip")
	// The first column of the tables has the names.
	rows := func(text string) (out [][]string) {
		for _, row := range regexp.MustCompile("(?m)^\\| (`[^|]*`) \\|").FindAllStringSubmatch(text, -1) {
			out = append(out, strings.Split(strings.Trim(row[1], "`"), "`, `"))
		}
		return out
	}
	var names []string
	for _, r := range rows(good) {
		if strings.HasPrefix(r[0], "menu") {
			names = append(names, r[0])
		}
	}
	want := Clip{Name: "menu", Frames: []int{0, 1, 2, 3}, Starts: []int{0, 400, 480, 560}, End: 1500}
	if got := Clips(names); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("%q: %v, want %v", names, got, want)
	}
	names[3], want.Plays = "menu@0560-1500x3", 3
	if got := Clips(names); !strings.Contains(good, names[3]) || len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("%q: %v, want %v", names, got, want)
	}
	wrong := rows(bad)
	if len(wrong) != 3 {
		t.Errorf("%d examples of what is no clip, want 3", len(wrong))
	}
	for _, names := range wrong {
		if got := Clips(names); len(got) != 0 {
			t.Errorf("%q: %v, want no clip", names, got)
		}
	}
}

// TestDemoFiles checks that the site publishes the current decoder and file.
func TestDemoFiles(t *testing.T) {
	for _, n := range []string{"pair.js", "pair.min.js", "dialogs.pair"} {
		a, err := os.ReadFile("web/" + n)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile("static/demo/" + n); err != nil || !bytes.Equal(a, b) {
			t.Errorf("static/demo/%s is out of date; copy it from web/", n)
		}
	}
}

// TestMinifiedDecoder checks that pair.min.js was made from the current pair.js.
func TestMinifiedDecoder(t *testing.T) {
	src, err := os.ReadFile("web/pair.js")
	if err != nil {
		t.Fatal(err)
	}
	min, err := os.ReadFile("web/pair.min.js")
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := bytes.Cut(min, []byte("\n"))
	if sum := sha256.Sum256(src); !bytes.HasSuffix(first, fmt.Appendf(nil, " %x", sum[:4])) {
		t.Error("web/pair.min.js is out of date; run scripts/minify.sh")
	}
}

// TestDecoderTypes checks that pair.min.d.ts names everything that pair.min.js exports.
func TestDecoderTypes(t *testing.T) {
	names := func(path, pattern string) (out []string) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(pattern).FindAllSubmatch(b, -1) {
			out = append(out, string(m[1]))
		}
		slices.Sort(out)
		return out
	}
	want := names("web/pair.js", `(?m)^export (?:async )?(?:class|function) (\w+)`)
	if got := names("web/pair.min.d.ts", `(?m)^export (?:class|function) (\w+)`); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("web/pair.min.d.ts has %q, but web/pair.js exports %q", got, want)
	}
}

// The landing page requests both modes by name and crops them together.
func TestLandscapeDemo(t *testing.T) {
	b, err := os.ReadFile("static/home/landscapes.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(file.Modes, []string{"light", "dark"}) {
		t.Fatalf("unexpected modes %q", file.Modes)
	}
	info := file.Info()
	// The range demo reads the header separately, then the blocks for one scene.
	if info.Direct || info.Header != 107 || len(b) != 123796 {
		t.Fatal("update the landscape request plan for the new file layout")
	}
	for name, size := range map[string]int{"alpine": 53630, "coast": 75365, "desert": 76212} {
		i := file.Find(name)
		if i < 0 {
			t.Fatalf("missing landscape %q", name)
		}
		if got := info.Header + info.TableBytes + info.Frames[i].PathBytes; got != size {
			t.Errorf("%s: got %d bytes to extract, want %d", name, got, size)
		}
		if w, h := file.Size(i); w != 800 || h != 310 {
			t.Fatalf("%s: got %dx%d", name, w, h)
		}
		light, err := file.RGBA(i, 0)
		if err != nil {
			t.Fatal(err)
		}
		dark, err := file.RGBA(i, 1)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(light, dark) {
			t.Errorf("%s: identical light and dark modes", name)
		}
	}
}

// The homepage decodes one PAIR file but quotes the sizes of separate PNGs.
func TestDialogComparison(t *testing.T) {
	page, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("static/demo/dialogs.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		for m, mode := range both {
			path := fmt.Sprintf("testdata/dialog/%d.%s.png", i, mode)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			label := fmt.Sprintf(`data-%s="%d"`, mode, info.Size())
			if !bytes.Contains(page, []byte(label)) {
				t.Errorf("homepage is missing the size of %s (%d bytes)", path, info.Size())
			}
			_, _, pixels := loadPNG(t, path)
			if !bytes.Equal(rgba(t, file, i, m), pixels) {
				t.Errorf("dialog %d in %s mode differs from %s", i, mode, path)
			}
		}
	}
}

// The video on the page of PAIR Studio packs the same dialogs, under these names.
func TestStudioVideo(t *testing.T) {
	page, err := os.ReadFile("static/studio/index.html")
	if err != nil {
		t.Fatal(err)
	}
	images := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
	for i, name := range []string{"1 Original", "2 Finished", "3 Error", "4 Selected", "5 Exporting", "6 Longer"} {
		images[i].Name = name
	}
	file, err := Encode(both, images)
	if err != nil {
		t.Fatal(err)
	}
	if size := fmt.Sprintf("%.1f KB", float64(len(file))/1000); !bytes.Contains(page, []byte("a file of "+size)) {
		t.Errorf("the page does not say that the file in the video takes %s (%d bytes)", size, len(file))
	}
}

// TestExportClip checks the clip on the reference page, which shows four of the dialogs.
func TestExportClip(t *testing.T) {
	b, err := os.ReadFile("static/demo/export.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	want := Clip{Name: "export", Frames: []int{0, 1, 2, 3}, Starts: []int{0, 1200, 2400, 4000}, End: 6500}
	if got := file.Clips(); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("%v, want %v", got, want)
	}
	for i, im := range fixture(t, "dialog", []string{"0", "3", "4", "1"}, both) {
		for m, p := range im.Pix {
			if !bytes.Equal(rgba(t, file, i, m), p) {
				t.Errorf("image %d mode %d differs", i, m)
			}
		}
	}
	page, err := os.ReadFile("docs/reference-implementation.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{fmt.Sprintf("The file takes %.1f KB", float64(len(b))/1000), strings.Join(file.Images, ".light.png\n") + ".light.png\n"} {
		if !strings.Contains(string(page), text) {
			t.Errorf("the page does not say %q", text)
		}
	}
}

// Check the opening statistic against the actual light-mode frames.
func TestSelectedRow(t *testing.T) {
	data, err := os.ReadFile("static/demo/dialogs.pair")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	original, selected := rgba(t, f, 0, 0), rgba(t, f, 3, 0)
	changed := 0
	for i := 0; i < len(original); i += 4 {
		if !bytes.Equal(original[i:i+4], selected[i:i+4]) {
			changed++
		}
	}
	if changed != 28049 || len(original) != 4*1200*800 {
		t.Errorf("expected 28,049 changed pixels out of 960,000, got %d out of %d", changed, len(original)/4)
	}
}

func TestColourDemo(t *testing.T) {
	data, err := os.ReadFile("static/home/reds.pair")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 82 || f.Space == nil || *f.Space != *DisplayP3() {
		t.Fatal("expected an 82-byte Display P3 sample")
	}
	pix := rgba(t, f, 0, 0)
	red := []byte{255, 0, 0, 255}
	ink := []byte{234, 51, 35, 255}
	if bytes.Count(pix, red) == 0 || bytes.Count(pix, ink) == 0 || bytes.Count(pix, red)+bytes.Count(pix, ink) != len(pix)/4 {
		t.Fatal("expected both P3 reds")
	}
	f.Space.ToSRGB(pix)
	if !bytes.Equal(pix, bytes.Repeat(red, len(pix)/4)) {
		t.Fatal("the word should disappear in sRGB")
	}
}

// TestDiagrams checks the PAIR file behind the landing page diagrams.
func TestDiagrams(t *testing.T) {
	b, err := os.ReadFile("static/home/how.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(file.Modes, []string{"light", "dark"}) {
		t.Errorf("unexpected modes %q", file.Modes)
	}
	size := map[string][2]int{}
	for i, name := range file.Images {
		w, h := file.Size(i)
		size[name] = [2]int{w, h}
	}
	for _, step := range []string{"changed", "moved", "once"} {
		if size[step+"-wide"] != [2]int{1920, 870} || size[step+"-small"] != [2]int{780, 1330} {
			t.Errorf("%s: wrong or missing sizes", step)
		}
	}
	page, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("12 pictures in %.1f KB", float64(len(b))/1000); !strings.Contains(string(page), want) {
		t.Errorf("the page does not say %q", want)
	}
}

// TestTreeDiagram checks the PAIR file behind the diagram on the introduction.
func TestTreeDiagram(t *testing.T) {
	b, err := os.ReadFile("static/demo/tree.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(file.Modes, []string{"light", "dark"}) || !slices.Equal(file.Images, []string{"tree-small", "tree-wide"}) {
		t.Errorf("unexpected modes %q or images %q", file.Modes, file.Images)
	}
}
