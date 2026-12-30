package pair

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Clip is a run of images that follow each other in time. A file says so in the names
// of its images, and nowhere else. These three are a clip that goes on for ever:
//
//	demo             shown first
//	demo@0120        shown after 120 milliseconds
//	demo@1080-1500   shown after 1080, and the last one: the clip ends after 1500
//
// With demo@1080-1500x2 for the last one, it would play twice. The images can be
// anywhere in the file, and each is an image like any other. So a decoder that knows
// nothing of clips shows the first one, which has the plain name.
type Clip struct {
	Name   string
	Frames []int // the images by their place in the list of names, in the order of time
	Starts []int // when each of them starts, in milliseconds; the first is 0
	End    int   // when the last one ends
	Plays  int   // how often it plays, 0 for ever
}

const (
	maxTime  = 999_999_999 // in milliseconds, more than 11 days
	maxPlays = 999_999
)

// moment is what the name of a later image says: CLIP@AT, or CLIP@AT-END or
// CLIP@AT-ENDxPLAYS for the last one.
type moment struct {
	image          int
	at, end, plays int
	digits         [2]int // how many at and end have
}

// readMoment reads the name of a later image, and gives the name of its clip. For any
// other name, that is "".
func readMoment(name string) (clip string, m moment) {
	cut := strings.LastIndexByte(name, '@')
	if cut < 1 {
		return "", m
	}
	at, rest, last := strings.Cut(name[cut+1:], "-")
	end, plays, counted := strings.Cut(rest, "x")
	if !digits(at, 9) || last && !digits(end, 9) || counted && (!digits(plays, 6) || plays[0] == '0') {
		return "", m
	}
	m.at, _ = strconv.Atoi(at)
	m.end, _ = strconv.Atoi(end)
	m.plays, _ = strconv.Atoi(plays)
	m.digits = [2]int{len(at), len(end)}
	return name[:cut], m
}

// digits reports whether s is a number of up to so many digits, and nothing else.
func digits(s string, most int) bool {
	return s != "" && len(s) <= most && strings.Trim(s, "0123456789") == ""
}

// Clips finds the clips among the names of a file's images, in the order of the images
// that they start with. If anything is wrong with the names of a clip, it is none, and
// all of its images are pictures on their own.
func Clips(names []string) []Clip {
	later := map[string][]moment{}
	for i, s := range names {
		if clip, m := readMoment(s); clip != "" {
			m.image = i
			later[clip] = append(later[clip], m)
		}
	}
	if len(later) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, s := range names {
		if seen[s] {
			delete(later, s) // it can't be said which of the two is the first
		}
		seen[s] = true
	}
	var out []Clip
	for i, s := range names {
		if clip, _ := readMoment(s); clip != "" || later[s] == nil {
			continue // a later image of one clip can't be the first of another
		}
		if c := (Clip{Name: s, Frames: []int{i}, Starts: []int{0}}); c.add(later[s]) {
			out = append(out, c)
		}
	}
	return out
}

// add puts in the images after the first, and says whether they fit together.
func (c *Clip) add(later []moment) bool {
	slices.SortFunc(later, func(a, b moment) int { return cmp.Compare(a.at, b.at) })
	digits := later[0].digits[0]
	for i, m := range later {
		want := [2]int{digits, 0}
		if i == len(later)-1 {
			want[1] = digits // only the last has an end
		}
		if m.at <= c.Starts[i] || m.digits != want {
			return false
		}
		c.Frames, c.Starts = append(c.Frames, m.image), append(c.Starts, m.at)
		c.End, c.Plays = m.end, m.plays
	}
	return c.End > c.Starts[len(later)]
}

// Clips finds the clips in a file.
func (f *File) Clips() []Clip { return Clips(f.Images) }

// ClipNames gives the names that make images a clip, from when each of them starts, when
// the last one ends, and how often the clip plays, 0 for ever. All times are in
// milliseconds, and the first is 0. There have to be at least two images.
func ClipNames(name string, starts []int, end, plays int) ([]string, error) {
	if clip, _ := readMoment(name); clip != "" || name == "" {
		return nil, fmt.Errorf("pair: a clip can't be called %q", name)
	}
	if len(starts) < 2 || starts[0] != 0 {
		return nil, errors.New("pair: a clip needs two images or more, and the first has to start at 0")
	}
	if end > maxTime || plays < 0 || plays > maxPlays {
		return nil, fmt.Errorf("pair: a clip can't take %d ms or play %d times", end, plays)
	}
	digits := len(strconv.Itoa(end))
	out := []string{name}
	for i, at := range starts[1:] {
		if at <= starts[i] || at >= end {
			return nil, errors.New("pair: the times of a clip have to go up")
		}
		out = append(out, fmt.Sprintf("%s@%0*d", name, digits, at))
	}
	last := &out[len(out)-1]
	*last += fmt.Sprintf("-%d", end)
	if plays > 0 {
		*last += fmt.Sprintf("x%d", plays)
	}
	if len(*last) > 1<<12 {
		return nil, errors.New("pair: the name of the clip is too long")
	}
	return out, nil
}
