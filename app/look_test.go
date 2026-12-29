package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image/color"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"
)

// A name that Lucide does not have draws nothing, and says nothing either.
func TestIcons(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	take := func(e ast.Expr) {
		if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if name, err := strconv.Unquote(l.Value); err == nil && name != "" {
				seen[name] = true
			}
		}
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if f, ok := n.Fun.(*ast.Ident); ok && f.Name == "icon" {
					take(n.Args[0])
				} else if ok && f.Name == "still" {
					take(n.Args[1])
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && k.Name == "icon" {
					take(n.Value)
				}
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					s, ok := l.(*ast.SelectorExpr)
					id, plain := l.(*ast.Ident)
					if (ok && s.Sel.Name == "icon" || plain && id.Name == "icon") && len(n.Rhs) == len(n.Lhs) {
						take(n.Rhs[i])
					}
				}
			case *ast.FuncDecl:
				if n.Name.Name == "modeIcon" {
					ast.Inspect(n, func(n ast.Node) bool {
						if r, ok := n.(*ast.ReturnStmt); ok {
							take(r.Results[0])
						}
						return true
					})
				}
			}
			return true
		})
	}
	if len(seen) < 25 {
		t.Errorf("only %d icons were found: %v", len(seen), seen)
	}
	for name := range seen {
		if _, ok := lucide.Lookup(name); !ok {
			t.Errorf("there is no icon called %s", name)
		}
	}
}

// However long it has marched, a dashed outline keeps to its place.
func TestDashed(t *testing.T) {
	r, err := ui.NewRenderer(300, 200, 1, themes().Light)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, offset := range []float64{0, 5, -5, -20, -1000.5, 1000.5} {
		r.Clear()
		empty := r.Image().RGBAAt(0, 0)
		dashed(r, ui.Rect{X: 60, Y: 60, W: 180, H: 80}, 20, color.NRGBA{255, 0, 0, 255}, offset)
		m, on := r.Image(), 0
		for y := range 200 {
			for x := range 300 {
				if m.RGBAAt(x, y) == empty {
					continue
				}
				if on++; x < 58 || x > 242 || y < 58 || y > 142 || x > 66 && x < 234 && y > 66 && y < 134 && (x > 80 && x < 220 || y > 80 && y < 120) {
					t.Fatalf("offset %v: something is drawn at %d, %d", offset, x, y)
				}
			}
		}
		if on < 300 || on > 1200 {
			t.Errorf("offset %v: %d pixels are drawn", offset, on)
		}
	}
}

// The light on a button is drawn in strips, and nobody is to see that.
func TestSlant(t *testing.T) {
	from, to, _ := hotColours(0)
	for _, scale := range []float64{1, 1.25, 2} {
		r, err := ui.NewRenderer(260, 120, scale, themes().Light)
		if err != nil {
			t.Fatal(err)
		}
		b := ui.Rect{X: 10.3, Y: 8, W: 104.4, H: 38}
		r.Clear()
		shade(r, b, 19, 165, from, to)
		want := *r.Image()
		want.Pix = slices.Clone(want.Pix)
		r.Clear()
		slant(r, b, 19, 165, from, to)
		got, off := r.Image(), 0
		for i, v := range want.Pix {
			off = max(off, max(int(v), int(got.Pix[i]))-min(int(v), int(got.Pix[i])))
		}
		if off > 12 { // around the corners
			t.Errorf("at %v times the size a pixel is %d away from what it was", scale, off)
		}
		r.Close()
	}
}

// A spring gets where it is going and then says that it rests: one that does not would
// keep the window awake.
func TestSprings(t *testing.T) {
	for name, make := range map[string]func(float64) spring{"snappy": snappy, "soft": soft, "lively": lively, "slow": slow, "calm": calm} {
		for _, dt := range []float64{1. / 120, 1. / 30, .1} {
			s := make(0)
			s.to = 300
			n := 0
			for s.step(dt, false) {
				if n++; math.Abs(s.at) > 450 || n > int(6/dt) {
					t.Fatalf("%s at %.3f s a frame: at %v after %d frames", name, dt, s.at, n)
				}
			}
			if s.at != 300 || s.vel != 0 {
				t.Errorf("%s came to rest at %v, moving %v", name, s.at, s.vel)
			}
		}
	}
	s := soft(0)
	if s.to = 5; !s.step(.01, true) || s.at != 5 || s.step(.01, true) {
		t.Errorf("with reduced motion: %+v, not there at once", s)
	}
}
