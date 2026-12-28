package pair

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestClips goes through the cases that the JavaScript decoder is tested with too.
func TestClips(t *testing.T) {
	var cases []struct {
		Why   string
		Names []string
		Clips []Clip
	}
	if err := json.Unmarshal(readFile(t, "testdata/clips.json"), &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got := Clips(c.Names)
		if len(got) != len(c.Clips) || len(got) > 0 && !reflect.DeepEqual(got, c.Clips) {
			t.Errorf("%s: %q gives %+v, want %+v", c.Why, c.Names, got, c.Clips)
		}
		for _, k := range got { // the same names come back from what they say
			names, err := ClipNames(k.Name, k.Starts, k.End, k.Plays)
			if err != nil {
				t.Errorf("%s: %v", c.Why, err)
			}
			for i, n := range names {
				if n != c.Names[k.Frames[i]] {
					t.Errorf("%s: %q is now %q", c.Why, c.Names[k.Frames[i]], n)
				}
			}
		}
	}
}

func TestClipNames(t *testing.T) {
	got, err := ClipNames("demo", []int{0, 120, 1080}, 1500, 1)
	if want := []string{"demo", "demo@0120", "demo@1080-1500x1"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q and %v, want %q", got, err, want)
	}
	for _, c := range []struct {
		why, name  string
		starts     []int
		end, plays int
	}{
		{"no image", "demo", nil, 10, 0},
		{"one image", "demo", []int{0}, 10, 0},
		{"a late start", "demo", []int{5, 7}, 10, 0},
		{"times that go down", "demo", []int{0, 7, 6}, 10, 0},
		{"the same time twice", "demo", []int{0, 7, 7}, 10, 0},
		{"an early end", "demo", []int{0, 7}, 7, 0},
		{"a time before the start", "demo", []int{0, -7}, 10, 0},
		{"too long", "demo", []int{0, 7}, maxTime + 1, 0},
		{"played less than never", "demo", []int{0, 7}, 10, -1},
		{"played too often", "demo", []int{0, 7}, 10, maxPlays + 1},
		{"no name", "", []int{0, 7}, 10, 0},
		{"a name of 4,092 bytes", strings.Repeat("n", 4092), []int{0, 7}, 10, 0},
		{"the name of a later image", "demo@7", []int{0, 7}, 10, 0},
	} {
		if got, err := ClipNames(c.name, c.starts, c.end, c.plays); err == nil {
			t.Errorf("%s: got %q", c.why, got)
		}
	}
	if got, err := ClipNames("demo", []int{0, 1}, maxTime, maxPlays); err != nil || len(Clips(got)) != 1 {
		t.Errorf("the longest clip: %q, %v", got, err)
	}
}
