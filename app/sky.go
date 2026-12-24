package main

import (
	"image/color"
	"math"
	"math/rand/v2"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The sky is what is behind everything: the PAIR logo as a place. By day the sun is
// over the ridge, and by night the moon. The water below the horizon is where the
// stage shows a picture's other mode, as its reflection.
//
// It drifts while someone is using the window, and comes to rest a few seconds
// after, so that a window left open costs nothing.

const (
	horizonOpen = .635 // the horizon with nothing open, as a part of the height
	restAfter   = 7.0  // seconds after the last input
	skyCoarse   = 4    // the light is soft: worked out at a quarter of the size
)

type star struct{ x, y, size, phase float64 }

type sky struct {
	night, horizon, focus, dawn spring // dawn is the opening: 0 before sunrise, 1 after
	mid                         spring // where the sun and the moon are, across
	leanX, leanY                spring
	time, energy, idle          float64
	x, y                        float64
	stars                       []star
	tested, broken              bool // the shader does not compile here: gradients instead
}

func newSky(night bool) *sky {
	s := &sky{night: slow(0), horizon: calm(horizonOpen), focus: calm(0), mid: calm(.5), dawn: slow(0), leanX: soft(0), leanY: soft(0), energy: 1}
	s.dawn.stiff, s.dawn.damp = 9, 6
	s.dawn.to = 1
	if night {
		s.night.set(1)
	}
	rng := rand.New(rand.NewPCG(7, 21)) // the same stars each time
	for range 90 {
		s.stars = append(s.stars, star{rng.Float64(), math.Pow(rng.Float64(), 1.3), .7 + 1.3*rng.Float64()*rng.Float64(), rng.Float64() * 2 * math.Pi})
	}
	return s
}

func (s *sky) setNight(on bool) {
	if s.night.to = 0; on {
		s.night.to = 1
	}
	s.idle = 0
}

// stand puts the horizon at a part of the height and the light at a part of the width,
// with the place out of focus behind an image, or sharp when it is all there is to see.
func (s *sky) stand(horizon, mid float64, behind bool) {
	s.horizon.to, s.mid.to = horizon, mid
	if s.focus.to = 0; behind {
		s.focus.to = 1
	}
}

func (s *sky) step(u *ui.UI, dt float64) bool {
	if x, y := u.PointerPosition(); x != s.x || y != s.y {
		s.x, s.y, s.idle = x, y, 0
		if v := u.Viewport; v.W > 0 && v.H > 0 {
			s.leanX.to, s.leanY.to = clamp01(x/v.W)*2-1, clamp01(y/v.H)*2-1
		}
	}
	return s.advance(dt, u.ReducedMotion)
}

func (s *sky) advance(dt float64, reduced bool) bool {
	moved := false
	for _, p := range []*spring{&s.night, &s.horizon, &s.focus, &s.dawn, &s.mid} {
		moved = p.step(dt, reduced) || moved
	}
	if reduced {
		return moved
	}
	s.idle += dt
	target := 1.0
	if s.idle > restAfter {
		target = 0
	}
	s.energy += (target - s.energy) * (1 - math.Exp(-dt*1.5))
	if math.Abs(s.energy-target) < .012 {
		s.energy = target
	}
	if s.energy > 0 {
		s.time += dt * s.energy
		moved = true
	}
	moved = s.leanX.step(dt, false) || moved
	return s.leanY.step(dt, false) || moved
}

// key changes whenever the picture of the sky does.
func (s *sky) key() uint64 {
	h := uint64(14695981039346656037)
	for _, v := range [...]float64{s.night.at, s.horizon.at, s.focus.at, s.dawn.at, s.mid.at, s.leanX.at, s.leanY.at, s.time} {
		h = (h ^ math.Float64bits(v)) * 1099511628211
	}
	return h
}

// skyShader paints the light: the sky, with clouds by day, a sunset on the way, and
// aurora by night, and the water, which has the sky's colours broken by ripples. Out
// of focus (clr.r) it paints the sun, the moon and the hills too, with soft edges.
// clr.g is where the light is across, from .4 of the width to .6.
// params is the time, the window's shape, how far into the night it is, and the
// horizon and the height of the light, packed into one number (packed).
const skyShader = `
func skHash(p vec2) float {
	q := fract(p*vec2(0.1031, 0.1030))
	q += dot(q, q.yx+vec2(33.33))
	return fract((q.x+q.y)*q.x)
}
func skNoise(p vec2) float {
	i, f := floor(p), fract(p)
	s := f*f*(vec2(3)-2*f)
	return mix(mix(skHash(i), skHash(i+vec2(1,0)), s.x), mix(skHash(i+vec2(0,1)), skHash(i+vec2(1,1)), s.x), s.y)
}
func skFlow(p vec2) float {
	v, amp := float(0), float(0.5)
	for i := 0; i < 4; i++ {
		v += amp*skNoise(p)
		p = vec2(p.x*1.6-p.y*1.2, p.x*1.2+p.y*1.6)+vec2(7.3, 2.9)
		amp *= 0.5
	}
	return v
}
func skRidge(x float) float {
	if x <= 0 || x >= 1 { return 0 }
	if x < 0.315 { return x/0.315 }
	if x < 0.393 { return mix(1.0, 0.73, (x-0.315)/0.078) }
	if x < 0.408 { return mix(0.73, 0.77, (x-0.393)/0.015) }
	if x < 0.504 { return mix(0.77, 0.45, (x-0.408)/0.096) }
	if x < 0.626 { return mix(0.45, 0.75, (x-0.504)/0.122) }
	if x < 0.773 { return mix(0.75, 0.37, (x-0.626)/0.147) }
	if x < 0.819 { return mix(0.37, 0.45, (x-0.773)/0.046) }
	return mix(0.45, 0.0, (x-0.819)/0.181)
}
func skHills(at vec2, horizon, left, wide, high, soft float) float {
	top := horizon-skRidge((at.x-left)/wide)*high
	return smoothstep(top-soft, top+soft, at.y)
}
func skTurn(day, dusk, dark vec3, night float) vec3 {
	return mix(mix(day, dusk, smoothstep(0.0, 0.5, night)), dark, smoothstep(0.45, 1.0, night))
}
func Transition(uv vec2, progress float, params vec4, clr vec4) vec4 {
	t, aspect, night := params.x, params.y, params.z
	horizon, lightY := floor(params.w)/2048, fract(params.w)*1.5-0.25
	focus, dawn := clr.r, clamp((progress-0.02)/0.96, 0, 1)
	up := clamp((horizon-uv.y)/horizon, 0, 1)
	down := clamp((uv.y-horizon)/(1-horizon), 0, 1)
	light := vec2((uv.x-0.4-0.2*clr.g)*aspect, uv.y-lightY)

	day := mix(vec3(1.0, 0.815, 0.43), vec3(0.998, 0.945, 0.83), smoothstep(0.0, 0.9, up))
	dusk := mix(mix(vec3(1.0, 0.53, 0.22), vec3(0.76, 0.32, 0.42), smoothstep(0.0, 0.45, up)), vec3(0.20, 0.17, 0.38), smoothstep(0.35, 1.0, up))
	dark := mix(vec3(0.065, 0.25, 0.39), vec3(0.012, 0.05, 0.118), smoothstep(0.0, 0.75, up))
	air := skTurn(day, dusk, dark, night)

	drift := vec2(uv.x*aspect*1.3+t*0.018, uv.y*3.4)
	cloud := smoothstep(0.42, 0.86, skFlow(drift+vec2(skFlow(drift*1.7+vec2(3.1, t*0.02)))))
	air = mix(air, mix(vec3(1.0, 0.985, 0.955), vec3(1.0, 0.64, 0.50), smoothstep(0.1, 0.5, night)), cloud*0.6*(1-smoothstep(0.35, 0.9, night))*smoothstep(0.02, 0.4, up))
	band := skFlow(vec2(uv.x*aspect*1.1+t*0.03, 4.7+t*0.012))
	curtain := smoothstep(0.32, 0.0, abs(up-0.36-0.42*(band-0.5)))*(0.35+0.65*skFlow(vec2(uv.x*aspect*5+t*0.05, 1.3)))
	air += vec3(0.02, 0.36, 0.36)*curtain*0.6*smoothstep(0.5, 1.0, night)

	near := exp(-dot(light, light)*mix(11.0, 15.0, night))
	air = mix(air, skTurn(vec3(1.0, 0.97, 0.87), vec3(1.0, 0.74, 0.38), vec3(0.42, 0.64, 0.74), night), near*mix(0.8, 0.34, night)*dawn)

	soft := 0.002+0.02*focus
	size := 0.085*min(aspect, 1.0)
	sun := smoothstep(size+soft, size-soft, length(light))*(1-smoothstep(0.35, 0.6, night))
	moon := smoothstep(size*0.82+soft, size*0.82-soft, length(light))*smoothstep(size*0.71-soft, size*0.71+soft, length(light-vec2(size*0.30, 0)))*smoothstep(0.45, 0.8, night)
	air = mix(air, mix(vec3(0.995, 0.965, 0.93), vec3(1.0, 0.68, 0.36), smoothstep(0.0, 0.4, night)), sun*focus)
	air = mix(air, vec3(0.98, 0.96, 0.94), moon*focus)
	far := skTurn(vec3(0.95, 0.67, 0.37), vec3(0.62, 0.28, 0.32), vec3(0.05, 0.20, 0.33), night)
	ridge := skTurn(vec3(0.80, 0.39, 0.03), vec3(0.37, 0.14, 0.19), vec3(0.026, 0.115, 0.215), night)
	air = mix(air, far, skHills(uv, horizon, -0.30, 1.05, 0.144, soft)*0.75*focus)
	air = mix(air, far, skHills(uv, horizon, 0.42, 0.98, 0.124, soft)*0.6*focus)
	air = mix(air, ridge, skHills(uv, horizon, -0.04, 1.12, 0.20, soft)*focus)

	ripple := skFlow(vec2(uv.x*aspect*2.2+t*0.05, down*22/(0.35+down)-t*0.10))
	depth := sqrt(down)
	sea := skTurn(mix(vec3(0.60, 0.885, 0.85), vec3(0.07, 0.68, 0.69), depth), mix(vec3(0.88, 0.50, 0.38), vec3(0.13, 0.24, 0.40), depth), mix(vec3(0.045, 0.24, 0.32), vec3(0.008, 0.065, 0.125), depth), night)
	mirror := vec2(uv.x+(ripple-0.5)*0.03*depth, 2*horizon-uv.y)
	sea = mix(sea, mix(sea, ridge, 0.45), skHills(mirror, horizon, -0.04, 1.12, 0.20, soft*1.5)*0.7*focus)
	path := exp(-light.x*light.x*mix(16.0, 26.0, night)/(0.3+down))
	glint := skTurn(vec3(1.0, 0.975, 0.88), vec3(1.0, 0.68, 0.38), vec3(0.50, 0.78, 0.82), night)
	sea = mix(sea, glint, smoothstep(0.48, 0.8, ripple)*(0.14+0.5*path*dawn)*(1-0.62*down)*mix(1.0, 0.6, night))

	edge := 0.0012+0.003*focus
	rgb := mix(air, sea, smoothstep(horizon-edge, horizon+edge, uv.y))
	rgb += (skHash(uv*vec2(1733, 977)+vec2(fract(t)*31))-0.5)*0.008
	return vec4(clamp(rgb, vec3(0), vec3(1)), 1)
}
`

// packed puts the horizon and the light's height into one of the shader's numbers.
func packed(horizon, light float64) float32 {
	return float32(math.Round(clamp01(horizon)*2048) + min(.999, clamp01((light+.25)/1.5)))
}

// ridge is the logo's skyline: along from 0 to 1, and up from the horizon, where 1
// is its highest peak.
var ridge = [][2]float64{{0, 0}, {.315, 1}, {.393, .73}, {.408, .77}, {.504, .45}, {.626, .75}, {.773, .37}, {.819, .45}, {1, 0}}

// hills stands the skyline on the horizon, w wide and h high, or upside down in
// the water for a negative h.
func hills(x, y, w, h float64) [][2]float64 { return shaped(ridge, x, y, w, h) }

// facets are the sides of the peaks, in the skyline's own measures.
var facets = []struct {
	lit    bool
	points [][2]float64
}{
	{false, [][2]float64{{0, 0}, {.315, 1}, {.292, .62}, {.306, .34}, {.255, 0}}},
	{false, [][2]float64{{.626, .75}, {.773, .37}, {.792, 0}, {.676, 0}, {.648, .30}, {.655, .50}}},
	{false, [][2]float64{{.819, .45}, {1, 0}, {.866, 0}, {.842, .24}}},
	{true, [][2]float64{{.315, 1}, {.393, .73}, {.408, .77}, {.452, .62}, {.405, .40}, {.372, .56}, {.340, .50}}},
	{true, [][2]float64{{.626, .75}, {.540, .54}, {.575, .30}, {.604, .44}}},
}

func shaped(points [][2]float64, x, y, w, h float64) [][2]float64 {
	out := make([][2]float64, len(points))
	for i, p := range points {
		out[i] = [2]float64{x + p[0]*w, y - p[1]*h}
	}
	return out
}

// lamp is where the middle of the sun or the moon is, as a part of the height. The
// sun goes down behind the hills before the moon comes up.
func (s *sky) lamp() float64 {
	n, up, h := clamp01(s.night.at), smooth(s.dawn.at), s.horizon.at
	if n < .5 {
		return lerp(h+.13, h-.34, up*(1-smooth(n*2)))
	}
	return lerp(h+.13, h-.36, up*smooth(n*2-1))
}

func (s *sky) paint(r *ui.Renderer, b ui.Rect) {
	n, f := clamp01(s.night.at), clamp01(s.focus.at)
	hy := b.Y + b.H*s.horizon.at
	if r.GPU() && !s.tested {
		s.tested = true
		s.broken = r.ValidateTransitionShader(&ui.TransitionShader{Name: "sky", Source: skyShader}) != nil
	}
	if r.GPU() && !s.broken {
		small := ui.Rect{X: b.X, Y: b.Y, W: math.Ceil(b.W / skyCoarse), H: math.Ceil(b.H / skyCoarse)}
		// The filter changes nothing that can be seen. With it, the renderer draws the
		// group at its own size, and not at the size it is shown.
		whole := ui.Composition{Opacity: 1, Transform: ui.Transform{ScaleX: skyCoarse, ScaleY: skyCoarse}, Filter: ui.Filter{}.WithSaturation(1.0001)}
		light := ui.Composition{Opacity: 1, Shader: &ui.TransitionShaderEffect{Effect: ui.TransitionCustom, Progress: .02 + .96*smooth(s.dawn.at),
			Shader: &ui.TransitionShader{Name: "sky", Source: skyShader,
				Parameters: [4]float32{float32(s.time), float32(b.W / b.H), float32(n), packed(s.horizon.at, s.lamp())}}}}
		_ = r.WithComposition(small, whole, func() {
			_ = r.WithComposition(small, light, func() {
				r.Fill(small, 0, color.NRGBA{R: uint8(f*255 + .5), G: uint8(clamp01((s.mid.at-.4)/.2)*255 + .5), A: 255})
			})
		})
	} else {
		r.FillVerticalGradient(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: hy - b.Y}, 0, mix(ui.RGB(0xfef1d5), ui.RGB(0x030e20), n), mix(ui.RGB(0xffd06e), ui.RGB(0x11405f), n))
		r.FillVerticalGradient(ui.Rect{X: b.X, Y: hy, W: b.W, H: b.Y + b.H - hy}, 0, mix(ui.RGB(0x99e0d9), ui.RGB(0x0a3a4e), n), mix(ui.RGB(0x18aeb0), ui.RGB(0x021220), n))
	}
	if f < .99 {
		r.WithOpacity(1-f, func() { s.place(r, b, hy, n) })
	}
	// Behind an open file it is paler, so that the pictures stand out.
	r.Fill(b, 0, alpha(r.Theme.Background, .3*f))
}

// place paints what stands in the light, with sharp edges.
func (s *sky) place(r *ui.Renderer, b ui.Rect, hy, n float64) {
	up, high := smooth(s.dawn.at), hy-b.Y
	lean, dip := s.leanX.at, s.leanY.at
	if n > .5 {
		for i, st := range s.stars {
			y := b.Y + st.y*high*.92
			a := smooth(n*2-1) * (.55 + .45*math.Sin(s.time*(.7+float64(i%5)*.23)+st.phase)) * smooth((hy-y)/60)
			if a > .03 {
				r.Fill(ui.Rect{X: b.X + b.W*st.x - lean*2, Y: y, W: st.size, H: st.size}, st.size/2, alpha(cream, a*.9))
			}
		}
	}
	size := min(b.W, b.H) * .085
	cx, cy := b.X+b.W*s.mid.at-lean*5, b.Y+b.H*s.lamp()-dip*3
	r.Clip(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: high}, 0, func() {
		if n < .5 {
			sun := ui.Rect{X: cx - size, Y: cy - size, W: 2 * size, H: 2 * size}
			r.Shadow(sun, size, size*1.1, alpha(mix(ui.RGB(0xfff3c9), ui.RGB(0xff9a4a), n*2.4), .85))
			r.Fill(sun, size, mix(ui.RGB(0xfffaee), ui.RGB(0xffb35f), n*2.4))
			glow(r, cx-size*.2, cy-size*.25, size*1.1, mix(white(1), ui.RGB(0xffe2ae), n*2.4), .9*(1-n))
			return
		}
		m := size * .82
		bite := ui.Rect{X: cx + m*(.365-.869), Y: cy - m*.869, W: 2 * .869 * m, H: 2 * .869 * m}
		r.ClipOutside(bite, bite.H/2, func() {
			r.Fill(ui.Rect{X: cx - m, Y: cy - m, W: 2 * m, H: 2 * m}, m, cream)
		})
	})
	tall := b.H * .20 * lerp(.55, 1, up)
	far := turning(ui.RGB(0xf2a95c), ui.RGB(0x9e4852), ui.RGB(0x0d3557), n)
	near := turning(orange, ui.RGB(0x5e2430), ui.RGB(0x061c35), n)
	r.Polygon(hills(b.X-b.W*.30-lean*4, hy, b.W*1.05, tall*.72), alpha(far, .75))
	r.Polygon(hills(b.X+b.W*.42-lean*4, hy, b.W*.98, tall*.62), alpha(far, .6))
	left, wide := b.X-b.W*.04-lean*9, b.W*1.12
	r.Polygon(hills(left, hy, wide, tall), near)
	// The sun is near the middle, so the sides that face away from it are in shade.
	lit := turning(ui.RGB(0xffb65a), ui.RGB(0xc9524e), ui.RGB(0x2f7f98), n)
	for _, f := range facets {
		if f.lit {
			r.Polygon(shaped(f.points, left, hy, wide, tall), alpha(lit, .20))
		} else {
			r.Polygon(shaped(f.points, left, hy, wide, tall), alpha(mix(ui.RGB(0x6b2400), ui.RGB(0x010814), n), .22))
		}
	}
	// Haze, over the foot of the hills.
	mist := turning(ui.RGB(0xffdf9c), ui.RGB(0xff9d63), ui.RGB(0x1f7388), n)
	deep := b.H * .17
	r.FillVerticalGradient(ui.Rect{X: b.X, Y: hy - deep, W: b.W, H: deep}, 0, alpha(mist, 0), alpha(mist, .42))
	below := ui.Rect{X: b.X, Y: hy, W: b.W, H: b.Y + b.H - hy}
	r.Clip(below, 0, func() {
		r.Polygon(hills(left, hy, wide, -tall*.95), alpha(turning(ui.RGB(0x0a9c9d), ui.RGB(0x4a2f4a), ui.RGB(0x031526), n), .42))
		// The light on the water, in broken strokes.
		ink := turning(ui.RGB(0xfff6dc), ui.RGB(0xffc27a), ui.RGB(0xd9f3f4), n)
		for i := range 15 {
			d := float64(i) / 15
			y := hy + 6 + d*d*below.H*.92
			w := size * (.45 + 1.35*d) * (.55 + .45*math.Sin(s.time*(.8+.13*float64(i%4))+float64(i)*2.1))
			x := cx + math.Sin(s.time*.6+float64(i)*1.7)*size*.35*(.4+d)
			h := 1.4 + 2.2*d
			r.Fill(ui.Rect{X: x - w, Y: y, W: 2 * w, H: h}, h/2, alpha(ink, .55*max(0, 1-d/.75)*up*lerp(1, .6, n)))
		}
	})
	r.Fill(ui.Rect{X: b.X, Y: hy - .5, W: b.W, H: 1}, 0, alpha(turning(ui.RGB(0xfffaf0), ui.RGB(0xffc9a0), ui.RGB(0x7fd6dc), n), lerp(.55, .28, n)))
}

// turning is a colour on its way from day to night, by way of the sunset.
func turning(day, dusk, dark color.NRGBA, night float64) color.NRGBA {
	return mix(mix(day, dusk, smooth(night*2)), dark, smooth((night-.45)/.55))
}
