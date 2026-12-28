package document

import (
	"image"
	"testing"
)

// A cursor and a scroll bar come and go, and it is the same page still. Whatever else is
// different makes it another one, however small it is.
func TestSteady(t *testing.T) {
	for _, theme := range []string{"0.light", "0.dark"} {
		page := dialog(t, theme)
		with := func(at image.Rectangle, v float64) *Picture { return painted(page, block{at, tone(v)}) }
		for what, c := range map[string]struct {
			at   []image.Rectangle
			same bool
		}{
			"nothing":                  {nil, true},
			"a cursor":                 {[]image.Rectangle{image.Rect(700, 100, 701, 116)}, true},
			"a large one":              {[]image.Rectangle{image.Rect(703, 105, 707, 145)}, true},
			"one that went elsewhere":  {[]image.Rectangle{image.Rect(700, 100, 702, 118), image.Rect(640, 300, 642, 318)}, true},
			"a scroll bar":             {[]image.Rectangle{image.Rect(page.W-17, 60, page.W-1, 300)}, true},
			"both":                     {[]image.Rectangle{image.Rect(700, 100, 702, 118), image.Rect(page.W-17, 60, page.W-1, 300)}, true},
			"that, and a scroll bar":   {[]image.Rectangle{image.Rect(700, 100, 702, 118), image.Rect(640, 300, 642, 318), image.Rect(page.W-17, 60, page.W-1, 300)}, true},
			"a line in a timeline":     {[]image.Rectangle{image.Rect(500, 100, 502, 400), image.Rect(620, 100, 622, 400)}, false},
			"a bar that went":          {[]image.Rectangle{image.Rect(500, 100, 512, 170), image.Rect(540, 100, 552, 170)}, false},
			"the bars of a chart":      {[]image.Rectangle{image.Rect(500, 100, 512, 170), image.Rect(540, 90, 552, 170), image.Rect(580, 40, 592, 170), image.Rect(620, 80, 632, 170)}, false},
			"a digit more":             {[]image.Rectangle{image.Rect(700, 100, 705, 116)}, false},
			"a tick":                   {[]image.Rectangle{image.Rect(700, 100, 714, 114)}, false},
			"a line under a tab":       {[]image.Rectangle{image.Rect(700, 100, 760, 102)}, false},
			"a list beside it":         {[]image.Rectangle{image.Rect(0, 0, 100, page.H)}, false},
			"a cursor and a digit":     {[]image.Rectangle{image.Rect(700, 100, 702, 118), image.Rect(640, 300, 647, 316)}, false},
			"something under a cursor": {[]image.Rectangle{image.Rect(700, 100, 702, 118), image.Rect(700, 118, 712, 128)}, false},
			"another page":             {[]image.Rectangle{image.Rect(0, 0, page.W, page.H)}, false},
		} {
			other := page
			for _, r := range c.at {
				other = painted(other, block{r, tone(131)})
			}
			if got := Steady(page, other); got != c.same || Steady(other, page) != got {
				t.Errorf("%s, %s: it is steady: %v", theme, what, got)
			}
		}
		// The last trace of something that fades is no difference.
		fades := func(by float64) *Picture {
			return painted(page, block{image.Rect(700, 100, 760, 110), tone(200)}, block{image.Rect(700, 104, 760, 106), tone(200 + by)})
		}
		if !Steady(fades(0), fades(seen)) || Steady(fades(0), fades(seen+1)) {
			t.Error(theme, "a trace that nobody sees counts, or one that is to be seen does not")
		}
		// A square cursor counts only where one is waited for, and not if more is different there.
		square, place := image.Rect(700, 100, 716, 132), image.Rect(690, 90, 726, 138)
		if Steady(page, with(square, 131)) || !Steady(page, with(square, 131), place) {
			t.Error(theme, "a square cursor counts, or does not where it may")
		}
		if Steady(page, painted(with(square, 131), block{image.Rect(716, 110, 780, 130), tone(131)}), place) {
			t.Error(theme, "what reaches beyond the place counts as well")
		}
		if Steady(page, with(image.Rect(400, 200, 420, 210), 131), place) {
			t.Error(theme, "what is elsewhere counts as well")
		}
	}
	if Steady(NewPicture(20, 20, make([]byte, 1600)), NewPicture(20, 24, make([]byte, 1920))) {
		t.Error("two sizes are the same")
	}
}
