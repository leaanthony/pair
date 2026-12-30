package document

import (
	"errors"
	"maps"
	"runtime"
	"slices"
	"unsafe"
)

// A picture that was worked out knows from what. So it can be worked out again when someone changes
// one of its colours, whatever was cut from the clip meanwhile.

type guessed struct {
	by    *Guess
	from  *Picture // as it was recorded
	under *Picture // the recorded one that is seen through a layer in it, if there is one
	tints []Tint
}

// Guessed says that the picture was worked out from the one in the other theme.
func (p *Picture) Guessed() bool { return p.Bare().guessed != nil }

// Tints are the colours of the picture that were worked out, the most common first.
func (p *Picture) Tints() []Tint {
	if q := p.Bare().guessed; q != nil {
		return q.tints
	}
	return nil
}

// job is a picture to work out.
type job struct {
	from  *Picture
	under *job // what is seen through a layer in it. Its picture is known already if it is a twin's
	asked bool // whether there is one is known
	v     *veil
	out   []uint32
	tints []Tint
	made  *Picture
	aside bool // it is only there for another one, and in no film
	stays bool // it is as it was
}

// pixels are those of a job that is done.
func (j *job) pixels() []uint32 {
	if j.out != nil {
		return j.out
	}
	return words(j.made.Pix())
}

// Film works out the pictures of a recording, in their order, and adds them to a film. said hears
// how many of how many are done.
func (g *Guess) Film(film *Film, pics []*Picture, said func(done, all int)) []*Picture {
	jobs, of := []*job{}, map[*Picture]*job{}
	for _, p := range pics {
		if p = p.Bare(); of[p] == nil {
			of[p] = &job{from: p}
			jobs = append(jobs, of[p])
		}
	}
	g.run(film, jobs, said)
	out := make([]*Picture, len(pics))
	for i, p := range pics {
		out[i] = of[p.Bare()].made
	}
	return out
}

func (g *Guess) run(film *Film, jobs []*job, said func(done, all int)) {
	all := len(jobs)
	twins, known := make([]sides, len(g.twins)), make([]*job, len(g.twins))
	for i, t := range g.twins {
		twins[i] = sides{words(t.From.Pix()), words(t.To.Pix())}
		known[i] = &job{from: t.From, made: t.To, out: twins[i].to}
	}
	var last *job // without a layer
	for len(jobs) > 0 {
		w, h := jobs[0].from.W, jobs[0].from.H
		part := jobs[:atOnce(jobs)]
		jobs = jobs[len(part):]
		held := make([][]uint32, len(part)) // so that they are put together only once
		for i, j := range part {
			held[i] = words(j.from.Pix())
			switch {
			case j.stays:
			case !j.asked && last != nil:
				j.look(g, held[i], append([]*job{last}, known...)...)
			case !j.asked:
				j.look(g, held[i], known...)
			case j.under != nil:
				for k, t := range g.twins {
					if t.From == j.under.from {
						j.under = known[k]
					}
				}
				j.v, _ = g.veiled(w, h, held[i], words(j.under.from.Pix()))
			}
			if j.v == nil {
				last = j
			}
		}
		for _, through := range []bool{false, true} { // what is under a layer comes first
			spread(len(part), func(i int) {
				if j := part[i]; !j.stays && through == (j.v != nil) {
					if through {
						j.v.to = j.under.pixels()
					}
					j.out, j.tints = g.one(w, h, held[i], twins, j.v)
				}
			})
		}
		for _, j := range part {
			if !j.aside {
				j.land(g, film)
				if j != last {
					j.out = nil
				}
			}
			j.v = nil
		}
		if last != nil && len(jobs) == 0 {
			last.out = nil
		}
		if said != nil {
			said(all-len(jobs), all)
		}
	}
}

// atOnce is how many of the next ones there is room for in the memory at a time. A photo takes far
// more than a page.
func atOnce(jobs []*job) int {
	const most = 400 << 20
	size := 0
	for n, j := range jobs {
		size += j.from.W * j.from.H * 12
		_, tiles := j.from.stored()
		for _, t := range tiles {
			size += len(t.data) * 45
		}
		if n > 0 && size > most || n == runtime.GOMAXPROCS(0) {
			return n
		}
	}
	return len(jobs)
}

// look finds a layer in the picture over one of some others. It has none if it is mostly like one.
func (j *job) look(g *Guess, px []uint32, over ...*job) {
	w, h, most := j.from.W, j.from.H, 0
	if slices.ContainsFunc(over, func(k *job) bool { return mostly(w, h, px, words(k.from.Pix())) }) {
		return
	}
	for _, k := range over {
		if v, n := g.veiled(w, h, px, words(k.from.Pix())); n > most {
			j.v, j.under, most = v, k, n
		}
	}
}

// land adds what was worked out to the film.
func (j *job) land(g *Guess, film *Film) {
	is := &guessed{by: g, from: j.from, tints: j.tints}
	if j.under != nil {
		is.under = j.under.from
	}
	p := film.Add(j.from.W, j.from.H, bytesOf(j.pixels()))
	if p.guessed != nil { // it is the same as the one before, from another one
		p = &Picture{W: p.W, H: p.H, tiles: p.tiles}
	}
	p.Space, p.Profile, p.guessed = j.from.Space, j.from.Profile, is
	j.made = p
}

func bytesOf(px []uint32) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&px[0])), len(px)*4)
}

// has says that a colour is in the picture where it was worked out.
func (p *guessed) has(at spot) bool {
	return slices.ContainsFunc(p.tints, func(t Tint) bool { return t.at == at })
}

// Tinted is the clip with one of the colours that were worked out changed, in all of its frames.
// said hears how many pictures of how many are done.
func (c *Clip) Tinted(t Tint, is [3]uint8, said func(done, all int)) (*Clip, error) {
	var by *Guess
	var jobs []*job
	of, recorded := map[*Picture]*job{}, map[*Picture]*job{} // by what they are, and by what they were worked out from
	for _, f := range c.Frames {
		for _, p := range f.Pics {
			if p == nil || !p.Guessed() || p.Bare().guessed.by.known != t.by || of[p.Bare()] != nil {
				continue
			}
			q := p.Bare()
			by = q.guessed.by // that of all of them
			j := &job{from: q.guessed.from, asked: true, made: q, tints: q.guessed.tints, stays: !q.guessed.has(t.at)}
			if u := q.guessed.under; u != nil {
				if recorded[u] == nil {
					recorded[u] = &job{from: u, asked: true, aside: true}
					jobs = append(jobs, recorded[u])
				}
				j.under = recorded[u]
				j.stays = j.stays && j.under.stays
			}
			if recorded[j.from] == nil {
				recorded[j.from] = j
			}
			of[q] = j
			jobs = append(jobs, j)
		}
	}
	if by == nil {
		return nil, errors.New("nothing in the clip was worked out")
	}
	g := &Guess{known: by.known, changed: maps.Clone(by.changed)}
	if g.changed == nil {
		g.changed = map[spot]uint32{}
	}
	g.changed[t.at] = uint32(255)<<24 | uint32(is[2])<<16 | uint32(is[1])<<8 | uint32(is[0])
	g.run(&Film{}, jobs, said)
	return c.with(func(_ int, pics []*Picture) []*Picture {
		for m, p := range pics {
			if p != nil && of[p.Bare()] != nil {
				pics[m] = of[p.Bare()].made.Pointed(p.Pointer())
			}
		}
		return pics
	})
}
