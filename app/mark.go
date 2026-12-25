package main

import (
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// mark paints the PAIR logo, from static/brand/pair.svg, in a square. Its measures
// are the drawing's own, 1056 across.
func mark(r *ui.Renderer, b ui.Rect) {
	k := b.W / 1056
	at := func(x, y float64) [2]float64 { return [2]float64{b.X + x*k, b.Y + y*k} }
	shape := func(points ...float64) [][2]float64 {
		out := make([][2]float64, 0, len(points)/2)
		for i := 0; i < len(points); i += 2 {
			out = append(out, at(points[i], points[i+1]))
		}
		return out
	}
	disc := func(x, y, radius float64) (ui.Rect, float64) {
		p := at(x-radius, y-radius)
		return ui.Rect{X: p[0], Y: p[1], W: 2 * radius * k, H: 2 * radius * k}, radius * k
	}
	r.Fill(b, b.W/2, navy)
	r.Clip(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: 502 * k}, 0, func() {
		r.Fill(b, b.W/2, gold)
		sun, round := disc(528, 184, 102)
		r.Fill(sun, round, cream)
	})
	r.Polygon(shape(7.6, 502, 335, 279, 417, 340, 432, 331, 532, 402, 659, 334, 812, 419, 860, 402, 1048.4, 502), orange)
	r.Polygon(shape(7.6, 502, 335, 715, 414, 657, 427, 665, 532, 590, 662, 665, 825, 573, 872, 593, 1048.4, 502), teal)
	moon, round := disc(535.6, 831, 111)
	bite, inner := disc(576.1, 831, 96.5)
	r.ClipOutside(bite, inner, func() { r.Fill(moon, round, cream) })
}
