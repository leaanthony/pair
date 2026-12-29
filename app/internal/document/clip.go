package document

import (
	"errors"
	"hash/maphash"
	"slices"
	"sync"

	"github.com/leaanthony/pair"
)

// Clip is an image that changes in time. Like a Picture, a Clip never changes itself: an
// edit makes another, of the same pictures.
type Clip struct {
	Frames []Frame // at least two
	End    int     // when the last one ends, in milliseconds
	Plays  int     // how often it plays, 0 for ever

	counted sync.Once
	size    int
}

// Frame is what an image looks like from At on, until the next one starts.
type Frame struct {
	At   int        // in milliseconds, 0 for the first
	Pics []*Picture // one for each mode, as in Image. A mode has pictures in all frames, or in none
}

// Dims is how large every frame of the clip is.
func (c *Clip) Dims() (w, h int) { return Image{Pics: c.Frames[0].Pics}.Size() }

var seed = maphash.MakeSeed()

func hash(b []byte) uint64 { return maphash.Bytes(seed, b) }

// NewClip makes a clip of some frames. Those that look like the one before go into that.
func NewClip(frames []Frame, end, plays int) (*Clip, error) {
	c := &Clip{End: end, Plays: plays}
	for i, f := range frames {
		until := end
		if i+1 < len(frames) {
			until = frames[i+1].At
		}
		switch {
		case i == 0 && f.At != 0, until <= f.At:
			return nil, errors.New("the times of the clip don't go up")
		case len(f.Pics) != len(frames[0].Pics):
			return nil, errors.New("the frames of the clip don't have the same modes")
		}
		for m, p := range f.Pics {
			first := frames[0].Pics[m]
			if (p == nil) != (first == nil) {
				return nil, errors.New("a frame of the clip has no picture for one of the modes")
			}
			if w, h := (&Clip{Frames: frames[:1]}).Dims(); p != nil && (p.W != w || p.H != h) {
				return nil, errors.New("the frames of the clip are not all of one size")
			}
		}
		if n := len(c.Frames); n == 0 || !slices.Equal(c.Frames[n-1].Pics, f.Pics) {
			c.Frames = append(c.Frames, f)
		}
	}
	if len(c.Frames) == 0 {
		return nil, errors.New("the clip has no frames")
	}
	return c, nil
}

// Until is when a frame ends.
func (c *Clip) Until(i int) int {
	if i+1 < len(c.Frames) {
		return c.Frames[i+1].At
	}
	return c.End
}

// Frame is the one that shows at a time.
func (c *Clip) Frame(at int) int {
	i, found := slices.BinarySearchFunc(c.Frames, at, func(f Frame, at int) int { return f.At - at })
	if !found {
		i--
	}
	return max(0, i)
}

// Keep is the part of a clip from one time to another. A frame that is cut lasts for as
// long as is left of it.
func (c *Clip) Keep(from, to int) (*Clip, error) {
	from, to = max(0, from), min(to, c.End)
	if from >= to {
		return nil, errors.New("nothing would be left of the clip")
	}
	var out []Frame
	for i, f := range c.Frames {
		if c.Until(i) > from && f.At < to {
			out = append(out, Frame{max(0, f.At-from), f.Pics})
		}
	}
	return NewClip(out, to-from, c.Plays)
}

// Cut is the clip without the part from one time to another.
func (c *Clip) Cut(from, to int) (*Clip, error) {
	from, to = max(0, from), min(to, c.End)
	if from >= to {
		return c, nil
	}
	if from == 0 && to == c.End {
		return nil, errors.New("nothing would be left of the clip")
	}
	var out []Frame
	for i, f := range c.Frames {
		if f.At < from {
			out = append(out, f)
		}
		if c.Until(i) > to { // the rest of it
			out = append(out, Frame{max(from, f.At-(to-from)), f.Pics})
		}
	}
	return NewClip(out, c.End-(to-from), c.Plays)
}

// Shorten is the clip with no frame lasting for longer than that.
func (c *Clip) Shorten(most int) (*Clip, error) {
	return c.timed(func(_, long int) int { return min(long, most) })
}

// Hold is the clip with one frame lasting for that long.
func (c *Clip) Hold(frame, long int) (*Clip, error) {
	return c.timed(func(i, was int) int {
		if i == frame {
			return long
		}
		return was
	})
}

func (c *Clip) timed(long func(i, was int) int) (*Clip, error) {
	out, at := make([]Frame, len(c.Frames)), 0
	for i, f := range c.Frames {
		out[i] = Frame{at, f.Pics}
		at += max(1, long(i, c.Until(i)-f.At))
	}
	return NewClip(out, at, c.Plays)
}

// Along is the clip with another recording of the same in one of its modes. The two go together
// by the clock: at any time there is what both had then, and the one that is shorter stays as it
// ended. They keep to a beat, in milliseconds. Nothing happens at the very same moment twice, and
// without that it would take two frames each time.
func (c *Clip) Along(mode int, other []Frame, end, beat int) (*Clip, error) {
	on := func(f Frame) int { return (f.At + beat/2) / beat }
	var out []Frame
	for t, i, j := 0, 0, 0; ; {
		for i+1 < len(c.Frames) && on(c.Frames[i+1]) <= t {
			i++
		}
		for j+1 < len(other) && on(other[j+1]) <= t {
			j++
		}
		pics := slices.Clone(c.Frames[i].Pics)
		pics[mode] = other[j].Pics[0]
		out = append(out, Frame{t * beat, pics})
		switch more, others := i+1 < len(c.Frames), j+1 < len(other); {
		case more && others:
			t = min(on(c.Frames[i+1]), on(other[j+1]))
		case more:
			t = on(c.Frames[i+1])
		case others:
			t = on(other[j+1])
		default:
			return NewClip(out, max(c.End, end, t*beat+1), c.Plays)
		}
	}
}

// with is the clip with each frame's pictures changed, which do gets a copy of.
func (c *Clip) with(do func(i int, pics []*Picture) []*Picture) (*Clip, error) {
	out := make([]Frame, len(c.Frames))
	for i, f := range c.Frames {
		out[i] = Frame{f.At, do(i, slices.Clone(f.Pics))}
	}
	return NewClip(out, c.End, c.Plays)
}

// names are those that its frames have in a file.
func (c *Clip) names(name string) ([]string, error) {
	starts := make([]int, len(c.Frames))
	for i, f := range c.Frames {
		starts[i] = f.At
	}
	return pair.ClipNames(name, starts, c.End, c.Plays)
}

// Size is how many bytes the clip's pictures take. What several share counts once.
func (c *Clip) Size() int {
	c.counted.Do(func() {
		seen := map[*tile]bool{}
		whole := map[*Picture]bool{}
		for i, f := range c.Frames {
			for m, p := range f.Pics {
				if p == nil || whole[p] {
					continue
				}
				whole[p] = true
				pix, tiles := p.stored()
				if tiles == nil {
					c.size += len(pix)
					continue
				}
				var was []*tile
				if i > 0 {
					_, was = c.Frames[i-1].Pics[m].stored()
				}
				for j, t := range tiles {
					if (j >= len(was) || was[j] != t) && !seen[t] {
						seen[t] = true
						c.size += t.size()
					}
				}
			}
		}
	})
	return c.size
}
