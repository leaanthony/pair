package main

import (
	"errors"
	"math"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// packer makes the file while the document is edited, a moment after the last change.
// So the size on show is the size that a save would write, and a save has little left
// to do. While the window is away nobody sees that size, and only a save has it made. It
// belongs to the UI thread.
type packer struct {
	s      *studio
	job    *packing         // the newest
	done   *document.Packed // the last that worked, which can be of a state before this one
	err    error            // why the state shown can't be packed
	turn   int
	active int // how many are being made
}

// packing is one state being made into a file. ready closes once packed or err is set.
type packing struct {
	state  *document.State
	ready  chan struct{}
	packed *document.Packed
	err    error
	wanted atomic.Bool   // to be saved, whatever is changed meanwhile
	moot   atomic.Bool   // nobody needs it any more
	far    atomic.Uint64 // how much of it is done, from 0 to 1, as the bits of a float64
}

const packAfter = 380 * time.Millisecond

func newPacker(s *studio) *packer { return &packer{s: s} }

func (p *packer) reset() {
	p.turn++
	p.leave()
	p.job, p.done, p.err = nil, nil, nil
}

// leave has the newest stop, if it is of a state that has gone and not to be saved.
func (p *packer) leave() {
	if p.job != nil && !p.job.wanted.Load() {
		p.job.moot.Store(true)
	}
}

// changed asks for a file of the document as it is now, soon.
func (p *packer) changed() {
	p.err = nil
	if p.job != nil && p.job.state != p.s.now {
		p.leave()
	}
	if p.s.doc == nil || p.done != nil && p.done.State == p.s.now {
		return
	}
	p.turn++
	turn, wait := p.turn, packAfter
	if p.done == nil {
		wait = 0 // there is no size to show yet
	}
	if len(p.s.problems) > 0 {
		return
	}
	time.AfterFunc(wait, func() {
		p.s.post(func() {
			if p.turn == turn {
				p.next()
			}
		})
	})
}

// next packs the document as it is now, if that is still to be done.
func (p *packer) next() {
	if p.active == 0 && p.busy() && !p.s.unseen {
		p.start(p.s.now)
	}
}

// busy says that the size on show is not that of the document as it is.
func (p *packer) busy() bool {
	return p.s.doc != nil && len(p.s.problems) == 0 && p.err == nil && (p.done == nil || p.done.State != p.s.now)
}

// far is how much of the file is made, from 0 to 1.
func (p *packer) far() float64 {
	if p.job == nil || p.job.state != p.s.now {
		return 0
	}
	return math.Float64frombits(p.job.far.Load())
}

// start packs a state, unless that has been done or is being done.
func (p *packer) start(state *document.State) *packing {
	if p.job != nil && p.job.state == state && !p.job.moot.Load() {
		return p.job
	}
	j := &packing{state: state, ready: make(chan struct{})}
	p.job = j
	p.active++
	doc := p.s.doc
	go func() {
		j.packed, j.err = document.Pack(state, func(done float64) bool {
			j.far.Store(math.Float64bits(done))
			return !j.moot.Load()
		})
		close(j.ready)
		p.s.post(func() {
			p.active--
			if p.s.doc != doc {
				p.next()
				return
			}
			if j.err == nil {
				p.done = j.packed
			} else if p.job == j {
				p.job = nil // it can be tried again
			}
			switch {
			case j.state == p.s.now && !errors.Is(j.err, document.ErrStopped):
				if p.err = j.err; j.err != nil {
					p.s.tell(j.err)
				}
			default: // it changed meanwhile
				p.next()
			}
			p.s.inspect.packed()
			p.s.redraw()
		})
		debug.FreeOSMemory() // it took much more than the file does, and Go would keep that for minutes
	}()
	return j
}
