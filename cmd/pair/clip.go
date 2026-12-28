package main

import (
	"fmt"
	"hash/maphash"
	"strings"
	"time"

	"github.com/leaanthony/pair"
)

// shot is an image to pack, from a PNG file for each mode.
type shot struct {
	name     string
	files    []string
	pictures []picture
	clip     int // which clip it is in, from 1, or 0 for none
	left     int // how many images were left out of the clip that starts with this one
}

// seed is for sums of pixels, which stand in for those of clips. There can be thousands
// of them, so they are read again when they are needed.
var seed = maphash.MakeSeed()

// same reports whether two pictures look the same.
func (p picture) same(q picture) bool {
	return p.w == q.w && p.h == q.h && p.sum == q.sum && (p.space == q.space || p.space != nil && q.space != nil && *p.space == *q.space)
}

// film names the images so that they are one clip, which shows each for the same time.
func film(shots []shot, name string, every time.Duration, plays int) error {
	starts := make([]int, len(shots)+1)
	for i := range starts {
		starts[i] = int((time.Duration(i) * every).Round(time.Millisecond).Milliseconds())
	}
	names, err := pair.ClipNames(name, starts[:len(shots)], starts[len(shots)], plays)
	for i, n := range names {
		shots[i].name = n
	}
	return err
}

// inTime puts the images of a clip in the order of time, right after its first.
func inTime(shots []shot) []shot {
	var names []string
	for _, s := range shots {
		names = append(names, s.name)
	}
	clips := pair.Clips(names)
	for k, c := range clips {
		for _, i := range c.Frames {
			shots[i].clip = k + 1
		}
	}
	var out []shot
	for i, s := range shots {
		if s.clip == 0 {
			out = append(out, s)
		} else if c := clips[s.clip-1]; c.Frames[0] == i {
			for _, k := range c.Frames {
				out = append(out, shots[k])
			}
		}
	}
	return out
}

// fewer leaves out the images of clips that look like the one before in every mode. That
// one is shown for longer instead.
func fewer(shots []shot) []shot {
	var out []shot
	first := 0 // the first image of the clip, in out
	for _, s := range shots {
		n := len(out) - 1
		if s.clip == 0 || n < 0 || out[n].clip != s.clip {
			first = len(out)
			out = append(out, s)
			continue
		}
		same := true
		for m, p := range s.pictures {
			same = same && p.same(out[n].pictures[m])
		}
		if !same {
			out = append(out, s)
			continue
		}
		out[first].left++
		// The name of the last image says when the clip ends. A single image is no clip.
		if _, end, last := strings.Cut(s.name[strings.LastIndexByte(s.name, '@'):], "-"); last && n > first {
			out[n].name += "-" + end
		}
	}
	return out
}

// sizes gives the bytes of data for each image, in all modes together.
func sizes(f *pair.File) []int {
	out := make([]int, len(f.Images))
	n := f.Info()
	for i, fr := range n.Frames {
		out[i*len(out)/len(n.Frames)] += fr.DataBytes
	}
	return out
}

// describeClip says in one line what a clip is. sizes is that of all images.
func describeClip(c pair.Clip, sizes []int) string {
	plays := "for ever"
	if c.Plays == 1 {
		plays = "once"
	} else if c.Plays > 1 {
		plays = fmt.Sprintf("%d times", c.Plays)
	}
	size := 0
	for _, i := range c.Frames {
		size += sizes[i]
	}
	return fmt.Sprintf("clip %q: %d images in %v, plays %s, %d bytes", c.Name, len(c.Frames), time.Duration(c.End)*time.Millisecond, plays, size)
}

// unsuited warns if so much changes in a clip that this is not the format for it.
func unsuited(c pair.Clip, sizes []int) string {
	size := 0
	for _, i := range c.Frames[1:] {
		size += sizes[i]
	}
	if size /= len(c.Frames) - 1; size > 10_000 {
		return fmt.Sprintf("warning: clip %q takes %d bytes for each image after the first. So much changes in it that a video is probably smaller", c.Name, size)
	}
	return ""
}
