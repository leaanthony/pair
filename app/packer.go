package main

import (
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// packer makes the file while the document is edited, a moment after the last change.
// So the size on show is the size that a save would write, and a save has little left
// to do. It belongs to the UI thread.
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
}

const packAfter = 380 * time.Millisecond

func newPacker(s *studio) *packer { return &packer{s: s} }

func (p *packer) reset() {
	p.turn++
	p.job, p.done, p.err = nil, nil, nil
}

// changed asks for a file of the document as it is now, soon.
func (p *packer) changed() {
	p.err = nil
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
			if p.turn == turn && p.active == 0 {
				p.start(p.s.now)
			}
		})
	})
}

// busy says that the size on show is not that of the document as it is.
func (p *packer) busy() bool {
	return p.s.doc != nil && len(p.s.problems) == 0 && p.err == nil && (p.done == nil || p.done.State != p.s.now)
}

// start packs a state, unless that has been done or is being done.
func (p *packer) start(state *document.State) *packing {
	if p.job != nil && p.job.state == state {
		return p.job
	}
	j := &packing{state: state, ready: make(chan struct{})}
	p.job = j
	p.active++
	doc := p.s.doc
	go func() {
		j.packed, j.err = document.Pack(state)
		close(j.ready)
		p.s.post(func() {
			p.active--
			if p.s.doc != doc {
				if p.active == 0 && p.s.doc != nil && p.busy() {
					p.start(p.s.now)
				}
				return
			}
			if j.err == nil {
				p.done = j.packed
			} else if p.job == j {
				p.job = nil // it can be tried again
			}
			if j.state == p.s.now {
				if p.err = j.err; j.err != nil {
					p.s.tell(j.err)
				}
			} else if p.active == 0 && p.busy() { // it changed meanwhile
				p.start(p.s.now)
			}
			p.s.inspect.packed()
			p.s.redraw()
		})
	}()
	return j
}
