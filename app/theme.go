package main

import (
	"image/color"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/skins"
)

// The colours of the PAIR logo: a gold day over an orange ridge, reflected in
// teal, with the moon in a navy night.
var (
	navy   = ui.RGB(0x012954)
	gold   = ui.RGB(0xfeca0a)
	cream  = ui.RGB(0xfbf5f0)
	orange = ui.RGB(0xc95f03)
	teal   = ui.RGB(0x02bdbc)
)

// themes are the window by day and by night.
func themes() skins.Family {
	f, _ := skins.Lookup("")

	d := f.Light
	d.Radius = inner + 1
	d.Background, d.Foreground = ui.RGB(0xfdf6ea), ui.RGB(0x0b2b4e)
	d.Card, d.CardForeground = ui.RGB(0xfffbf4), d.Foreground
	d.Popover, d.PopoverForeground = ui.RGB(0xfffcf7), d.Foreground
	d.Primary, d.PrimaryForeground = ui.RGB(0xb85503), ui.RGB(0xffffff)
	d.Secondary, d.SecondaryForeground = ui.RGB(0xf5e8d3), d.Foreground
	d.Muted, d.MutedForeground = ui.RGB(0xf6ecdc), ui.RGB(0x566a81)
	d.Accent, d.AccentForeground = ui.RGB(0xfbe9c8), d.Foreground
	d.Destructive = ui.RGB(0xc0322b)
	d.Border, d.Input, d.Ring = ui.RGB(0xe8dac2), ui.RGB(0xdccbae), ui.RGB(0xd97a1c)
	d.Dark = false

	n := f.Dark
	n.Radius = inner + 1
	n.Background, n.Foreground = ui.RGB(0x051427), ui.RGB(0xeef4fb)
	n.Card, n.CardForeground = ui.RGB(0x0c2340), n.Foreground
	n.Popover, n.PopoverForeground = ui.RGB(0x0d2543), n.Foreground
	n.Primary, n.PrimaryForeground = gold, ui.RGB(0x10233a)
	n.Secondary, n.SecondaryForeground = ui.RGB(0x14304f), n.Foreground
	n.Muted, n.MutedForeground = ui.RGB(0x102a48), ui.RGB(0x9db3cb)
	n.Accent, n.AccentForeground = ui.RGB(0x173a5f), n.Foreground
	n.Destructive = ui.RGB(0xff7a70)
	n.Border, n.Input, n.Ring = ui.RGB(0x1d3d60), ui.RGB(0x2a5078), ui.RGB(0xffd84a)
	n.Dark = true

	f.Light, f.Dark, f.Skin = d, n, skin{f.Skin}
	return f
}

// darkness is how far a theme is from day to night, 0 to 1, also while one is
// changing into the other.
func darkness(t ui.Theme) float64 {
	c := t.Background
	return clamp01(1 - (float64(c.R)-5)/(0xfd-5))
}

// tint is the light behind what is chosen: orange by day, gold by night.
func tint(night float64) color.NRGBA { return turning(ui.RGB(0xe0761a), ui.RGB(0xf0705a), gold, night) }

// warning is the ink of what needs attention. It always comes with an icon or words.
func warning(night float64) color.NRGBA { return mix(ui.RGB(0xb3400e), ui.RGB(0xffb45e), night) }

// veil is a wash over the page: dark by day, light by night.
func veil(night, a float64) color.NRGBA { return alpha(mix(navy, white(1), night), a) }

// pane is the glass that the panels are made of: enough of the page's colour to
// read on, and clear enough to see the light move behind it.
func pane(radius, night float64) ui.GlassOptions {
	frost, saturation := .9, 1.35
	t := turning(ui.RGB(0xfffaf1), ui.RGB(0x9a7480), ui.RGB(0x0a1f38), night)
	return ui.GlassOptions{Radius: radius, Thickness: 10, BevelRadius: 9, Frost: &frost, Saturation: &saturation,
		Tint: alpha(t, lerp(.62, .6, night))}
}

// surface paints a panel: its shadow, its glass and the light on its edge.
func surface(r *ui.Renderer, b ui.Rect, radius float64) {
	n := darkness(r.Theme)
	r.Shadow(ui.Rect{X: b.X + 4, Y: b.Y + 10, W: b.W - 8, H: b.H - 6}, radius, 34, alpha(mix(ui.RGB(0x7a4a10), black(1), n), lerp(.16, .42, n)))
	r.LiquidGlass(b, pane(radius, n))
	rim(r, b, radius, lerp(.85, .2, n), lerp(.35, .05, n))
}
