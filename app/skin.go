package main

import (
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// skin is the toolkit's look, except that what comes up over the window is made of the
// same glass as the panels: dialogs, menus and hints.
type skin struct{ ui.Skin }

// PaintsOnlyFromArguments lets the toolkit keep what it painted for a control that has
// not changed.
func (skin) PaintsOnlyFromArguments() {}

// OwnsSelectionIndicator would be lost by the embedding.
func (s skin) OwnsSelectionIndicator(k ui.Kind) bool {
	owner, ok := s.Skin.(ui.SelectionIndicatorSkin)
	return ok && owner.OwnsSelectionIndicator(k)
}

func (s skin) PaintSurface(r *ui.Renderer, p *ui.SurfacePaint) bool {
	n := darkness(r.Theme)
	switch p.Kind {
	case ui.SurfaceScrim: // dusk, deeper toward the corners
		c := mix(ui.RGB(0x0a2a4a), ui.RGB(0x01060d), n)
		_ = r.DrawSurface(p.Bounds, ui.SurfaceStyle{Fill: ui.Paint{Gradient: &ui.Gradient{Kind: ui.CircleGradient, X0: .5, Y0: .48, X1: 1,
			Stops: []ui.ColorStop{{Color: alpha(c, lerp(.26, .42, n))}, {Offset: 1, Color: alpha(c, lerp(.62, .8, n))}}}}})
		return true
	case ui.SurfaceModalPanel:
		raised(r, p.Bounds, 24, 60, .9)
		return true
	case ui.SurfaceTooltip:
		raised(r, p.Bounds, 9, 16, .94)
		p.Ink = r.Theme.PopoverForeground
		return true
	}
	return s.Skin.PaintSurface(r, p)
}

func (skin) PaintMenuSurface(r *ui.Renderer, b ui.Rect, _ bool) bool {
	raised(r, b, corner, 34, .88)
	return true
}

func (s skin) PaintMenuItem(r *ui.Renderer, item ui.MenuItemPaint) bool {
	kind := item.Option.Kind
	if item.State.Focused && !item.State.Disabled && kind != ui.MenuSeparator && kind != ui.MenuLabel {
		n := darkness(r.Theme)
		c := tint(n)
		if item.Option.Variant == ui.Destructive {
			c = r.Theme.Destructive
		}
		shade(r, item.Bounds, inner, 100, alpha(c, .34), alpha(c, .16))
		item.State.Focused = false // it is lit already
	}
	return s.Skin.PaintMenuItem(r, item)
}

// raised is a pane of glass over the window, frosted enough to read on. body is how much
// of the page's colour is in it.
func raised(r *ui.Renderer, b ui.Rect, radius, shadow, body float64) {
	n := darkness(r.Theme)
	r.Shadow(ui.Rect{X: b.X + 6, Y: b.Y + shadow*.28, W: b.W - 12, H: b.H - 4}, radius, shadow, black(lerp(.26, .55, n)))
	glass := pane(radius, n)
	glass.Tint = alpha(r.Theme.Popover, body)
	r.LiquidGlass(b, glass)
	rim(r, b, radius, lerp(.95, .3, n), lerp(.45, .08, n))
}
