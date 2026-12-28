package document

import (
	"bytes"
	"image"
	"testing"
)

// A pointer is drawn into a picture of a film, and into one that is by itself, in the same
// way. Everything around it stays, and what was under it can come back.
func TestPointer(t *testing.T) {
	const w, h = 300, 200
	pix := scene(w, h, 5, false)
	film := (&Film{}).Add(w, h, pix)
	alone := NewPicture(w, h, pix)
	for _, at := range []Pointer{{100, 60, 1}, {126, 120, 2}, {0, 0, 2}, {-6, -9, 2}, {290, 190, 1.5}, {299, 199, 1}} {
		p, q := film.Pointed(at), alone.Pointed(at)
		if !bytes.Equal(p.Pix(), q.Pix()) {
			t.Errorf("%+v: it is not the same in a film", at)
		}
		if p.Bare() != film || q.Bare() != alone || p.Pointer() != at || !bytes.Equal(film.Pix(), pix) || !bytes.Equal(alone.Pix(), pix) {
			t.Errorf("%+v: the picture without it is not as it was", at)
		}
		s := int(at.Scale + .5)
		near := image.Rect(at.X-2*s, at.Y-2*s, at.X+13*s+1, at.Y+20*s+1)
		other := 0
		for i := 0; i < len(pix); i += 4 {
			if here := image.Pt(i/4%w, i/4/w); !bytes.Equal(pix[i:i+4], p.Pix()[i:i+4]) {
				if other++; !here.In(near) {
					t.Fatalf("%+v: %v is another colour", at, here)
				}
			}
		}
		if at.X >= 0 && other == 0 {
			t.Errorf("%+v: nothing is drawn", at)
		}
		tiles := 0
		for i, t := range p.tiles {
			if t != film.tiles[i] {
				tiles++
			}
		}
		if tiles > 4 {
			t.Errorf("%+v: %d squares are new", at, tiles)
		}
		if p.Pointed(Pointer{}) != film {
			t.Errorf("%+v: it does not go", at)
		}
	}
	for _, at := range []Pointer{{}, {-40, 50, 1}, {400, 50, 1}, {50, 230, 1}} {
		if film.Pointed(at) != film {
			t.Errorf("%+v: there is something to see of it", at)
		}
	}

	// In the middle it is black, whatever is under it, and at the edge white.
	dark := (&Film{}).Add(w, h, scene(w, h, 5, true)).Pointed(Pointer{100, 60, 2})
	light := film.Pointed(Pointer{100, 60, 2})
	for _, p := range []*Picture{light, dark} {
		if got := p.Pix()[((60+20)*w+100+6)*4:][:4]; !bytes.Equal(got, []byte{0, 0, 0, 255}) {
			t.Errorf("the middle is %v", got)
		}
		if got := p.Pix()[((60+20)*w+100-1)*4:][:4]; !bytes.Equal(got, []byte{255, 255, 255, 255}) {
			t.Errorf("the edge is %v", got)
		}
	}
	// Where nothing is under it, it stays half there.
	if p := NewPicture(40, 40, make([]byte, 40*40*4)).Pointed(Pointer{10, 10, 1}); p.Pix()[(16*40+13)*4+3] != 255 || p.Pix()[3] != 0 {
		t.Error("it is not right over nothing")
	}
}

// Without its pointer, a clip has a frame for each thing that happened in the window.
func TestClipWithoutPointer(t *testing.T) {
	f := &Film{}
	var frames []Frame
	for i := range 6 {
		p := f.Add(80, 40, scene(80, 40, i/3, false))
		frames = append(frames, Frame{i * 40, []*Picture{p.Pointed(Pointer{10 + i*5, 10, 1}), nil}})
	}
	c, err := NewClip(frames, 240, 2)
	if err != nil || len(c.Frames) != 6 || !c.HasPointer() {
		t.Fatalf("the clip is %+v, %v", c, err)
	}
	bare, err := c.Bare()
	if err != nil || len(bare.Frames) != 2 || bare.HasPointer() || bare.Frames[1].At != 120 || bare.End != 240 || bare.Plays != 2 {
		t.Errorf("without it, the clip is %+v, %v", bare, err)
	}
}
