package main

import (
	"context"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// agent is one that is connected to the app of a test.
type agent struct {
	b *bench
	c *mcp.ClientSession
}

func connect(address string) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: address, MaxRetries: -1}, nil)
}

func (b *bench) agent() *agent {
	b.t.Helper()
	c, err := connect(b.kept.Agents.address())
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { c.Close() })
	return &agent{b, c}
}

// use has it use a tool, and is what that says. An error begins with a cross.
func use(c *mcp.ClientSession, tool string, with map[string]any) string {
	r, err := c.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: with})
	if err != nil {
		return "✗ " + err.Error()
	}
	text := ""
	for _, c := range r.Content {
		text += c.(*mcp.TextContent).Text
	}
	if r.IsError {
		return "✗ " + text
	}
	return text
}

// says is that for the app of a test, whose window has to go on meanwhile.
func (a *agent) says(tool string, with map[string]any) string {
	a.b.t.Helper()
	got, text := make(chan string, 1), ""
	go func() { got <- use(a.c, tool, with) }()
	a.b.until("the agent hears of "+tool, func() bool {
		select {
		case text = <-got:
			return true
		default:
			return false
		}
	})
	a.b.run(.1)
	return text
}

func (a *agent) want(tool string, with map[string]any, text string) {
	a.b.t.Helper()
	a.b.want(tool, a.says(tool, with), text)
}

// An agent makes a clip in light and dark, and the person has it then.
func TestAgent(t *testing.T) {
	kept := filepath.Join(t.TempDir(), "settings.json")
	b := newBenchOf(t, settings{path: kept})
	var s *screen
	at := 0
	s = b.screen(func(dark bool, n int) *image.NRGBA { // its app takes a while to be in another theme
		return walking(320, 240, at, dark == (len(s.swaps) == 0 || n >= s.since+4))
	})
	s.dark = true
	does := func(i int) { s.Lock(); at = i; s.Unlock() }

	copied := new(memo)
	b.u.Clipboard = copied
	b.studio.run("agents")
	b.run(.5)
	b.want("it is off at first", b.agents.state.Get()+b.agents.line.Get(), "Agents can't record")
	b.shoot("agents-off")
	b.click("agents-command")
	b.want("there is nothing to copy", *copied, memo(""))
	b.click("agents-turn")
	b.run(.3)
	b.want("it is on", b.agents.state.Get(), "Agents can record")
	b.click("agents-command")
	b.want("for Claude Code", string(*copied), "claude mcp add --scope user --transport http pair-studio "+b.kept.Agents.address())
	b.want("what to do with it", b.agents.line.Get(), "Copied. Run it once in a terminal.")
	b.run(.3)
	b.shoot("agents")
	b.click("agents-address")
	b.want("for any other", string(*copied), b.kept.Agents.address())
	b.click("agents-done")
	b.run(.4)

	a := b.agent()
	all, err := a.c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range all.Tools {
		names = append(names, tool.Name)
	}
	b.want("the tools", names, []string{"finish", "start", "step"})

	const none = "✗ there is no clip to go on with. Either start was not called, or the person ended it in PAIR Studio"
	a.want("step", nil, none)
	a.want("finish", nil, none)
	a.want("start", map[string]any{"app": "Preview"}, "✗ there is no window of “Preview” on the screen")
	if text := a.says("start", map[string]any{"theme": "blue"}); !strings.HasPrefix(text, "✗ ") {
		t.Errorf("a theme that there isn't: %s", text)
	}
	b.want("nothing began", b.recording(), false)

	a.want("start", map[string]any{"app": "text edit"}, "The clip is of “Text Edit”, 320 × 240 on the screen. Call step for how it looks now.")
	b.want("the person sees it", b.picker.title.Get()+", "+b.picker.usual, "Step by step, An agent takes each picture")
	a.want("start", nil, "✗ something is being recorded already. If it is a clip of yours, call finish first")
	a.want("step", nil, "Step 1 is taken. The clip is 1 s long now.")
	b.want("the person sees that", b.picker.title.Get()+", "+b.picker.usual, "Step 1, An agent takes each picture")
	b.want("the theme is as it was", s.dark, true)
	does(1)
	a.want("step", map[string]any{"seconds": .1}, "Step 2 is taken. The clip is 1.1 s long now.")
	a.want("step", map[string]any{"seconds": .4}, "Step 3 is taken. The clip is 1.5 s long now. It looks like the one before, so that one lasts longer.")
	does(2)
	a.want("step", map[string]any{"seconds": 2}, "Step 4 is taken. The clip is 3.5 s long now.")
	b.want("nothing is in a file yet", b.doc == nil, true)
	a.want("finish", nil, "The clip is “text-edit” in PAIR Studio, with 4 steps in 3.5 s. It is not saved yet: the person can look at it there, trim it and save it.")
	b.until("the person is told", func() bool { return b.toast.passing })
	b.want("the images", b.names(), "text-edit ")
	b.want("the modes", b.modesOf("text-edit"), "light dark ")
	c := b.lines.clip
	when := []int{}
	for i, f := range c.Frames {
		when = append(when, f.At)
		for m, dark := range []bool{false, true} {
			if string(f.Pics[m].Pix()) != string(walking(320, 240, i, dark).Pix) {
				t.Errorf("step %d is not right with dark %v", i+1, dark)
			}
		}
	}
	b.want("when each is", append(when, c.End), []int{0, 1000, 1500, 3500})

	a.want("start", map[string]any{"theme": "light"}, "The clip is of “Text Edit”, 320 × 240 on the screen. Call step for how it looks now.")
	b.want("the theme waits for the steps", s.dark, false)
	a.want("finish", nil, "✗ no steps were taken, so there is no clip")
	b.want("the theme is as it was", s.dark, true)
	a.want("start", map[string]any{"menus": true}, "The clip is of “Text Edit”, 320 × 240 on the screen. Call step for how it looks now.")
	a.want("step", nil, "Step 1 is taken. The clip is 1 s long now.")
	a.want("finish", map[string]any{"discard": true}, "The clip is gone.")
	b.want("the images", b.names(), "text-edit ")

	a.want("start", nil, "The clip is of “Text Edit”, 320 × 240 on the screen. Call step for how it looks now.")
	a.want("step", nil, "Step 1 is taken. The clip is 1 s long now.")
	b.studio.run("steps") // the person ends it
	b.until("it is over", func() bool { return !b.recording() && b.names() == "text-edit text-edit-2 " })
	a.want("step", nil, none)

	// Nobody else gets in, and nobody at all once it is off.
	for path, want := range map[string]int{"/mcp/" + b.kept.Agents.Secret: http.StatusMethodNotAllowed, "/mcp/": http.StatusNotFound, "/mcp/" + b.kept.Agents.Secret[1:]: http.StatusNotFound, "/": http.StatusNotFound} {
		if got := asks(t, b.kept.Agents.address(), path, ""); got != want {
			t.Errorf("%s: %d, want %d", path[:4], got, want)
		}
	}
	b.want("by another name for this computer", asks(t, b.kept.Agents.address(), "/mcp/"+b.kept.Agents.Secret, "example.com"), http.StatusForbidden)
	was := b.kept.Agents
	b.studio.run("agents")
	b.run(.5)
	b.click("agents-turn")
	b.want("it is off", b.agents.state.Get(), "Agents can't record")
	if text := use(a.c, "step", nil); !strings.HasPrefix(text, "✗ ") || strings.Contains(text, "no clip") {
		t.Errorf("once it is off: %s", text)
	}
	b.click("agents-turn")
	b.want("the address stays", b.kept.Agents, was)
	b.finish()

	if st, err := os.Stat(kept); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("others can read the settings: %v, %v", st.Mode(), err)
	}
	next := newBenchOf(t, loadSettings(kept))
	next.agents.start()
	next.want("the address the next time", next.kept.Agents, was)
	next.agent()

	// Another one has the port meanwhile.
	third := newBenchOf(t, loadSettings(kept))
	third.agents.start()
	third.run(.6)
	third.want("what is said", third.noted.text.Get(), "Another app has the address for agents, so they need a new one")
	third.want("the secret stays", third.kept.Agents.Secret, was.Secret)
	third.want("there is another port", third.kept.Agents.Port != was.Port, true)
	third.agent()
	third.finish()
	next.finish()
}

// asks is the answer to a plain request, by a name for this computer if there is one.
func asks(t *testing.T, address, path, host string) int {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, address[:strings.Index(address, "/mcp/")]+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host, r.Header = host, http.Header{"Accept": {"text/event-stream"}}
	got, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	got.Body.Close()
	return got.StatusCode
}

// inMenu opens the menu, and presses one item after another there, by hand. It says where each is.
func (b *bench) inMenu(there func(at ui.Rect), names ...string) {
	b.t.Helper()
	at := b.bounds("menu")
	for i := 0; ; i++ {
		there(at)
		b.press(at.X+at.W/2, at.Y+at.H/2)
		b.run(.4)
		if i == len(names) {
			return
		}
		all := b.u.AccessibilityTree()
		n := slices.IndexFunc(all, func(n ui.AccessibilityNode) bool {
			return n.Name == names[i] && strings.HasPrefix(n.WidgetID, "menu::")
		})
		if n < 0 {
			b.t.Fatalf("there is no %s in the menu", names[i])
		}
		at = all[n].Bounds
	}
}

func TestAgentsInTheMenu(t *testing.T) {
	draws(t, true)
	b := newBench(t)
	b.screen(plain)
	b.keyboard()
	b.inMenu(func(ui.Rect) {}, "Capture", "Agents…")
	b.want("the dialog is open", b.agents.open.Get(), true)
	b.shoot("agents-by-menu")
	b.tap(ui.KeyEscape)
	b.run(.4)
	b.want("Escape closes it", b.agents.open.Get(), false)
}

// It says so where an agent can't record, or not in both themes.
func TestAgentWhereItCant(t *testing.T) {
	b := newBench(t)
	s := b.screen(plain)
	if err := b.agents.listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.agents.stop)
	a := b.agent()
	s.refuses = true
	a.want("start", nil, "✗ PAIR Studio may not take pictures of other windows yet. The person at the computer has to allow that first")
	b.want("the person hears of it", b.toast.title, "PAIR Studio can't see other windows yet")
	s.refuses = false

	turns := b.camera.setDark
	b.camera.setDark = nil // as on a desktop other than GNOME
	a.want("start", map[string]any{"theme": "both"}, "✗ PAIR Studio can't swap the theme of this desktop. Leave the theme out, and it records the one that is there")
	a.want("start", nil, "The clip is of “Text Edit”, 320 × 240 on the screen. Call step for how it looks now.")
	a.want("step", nil, "Step 1 is taken. The clip is 1 s long now.")
	s.look = func(bool, int) *image.NRGBA { return nil }
	a.want("step", nil, "✗ the app does not answer")
	a.want("finish", nil, "The clip is “text-edit” in PAIR Studio, with 1 step in 1 s. It is not saved yet: the person can look at it there, trim it and save it.")
	b.want("the modes", b.modesOf("text-edit"), "light ")
	b.camera.setDark = turns

	b.camera.chosen = true // as under Wayland
	a.want("start", nil, "✗ PAIR Studio can't record on this desktop")
	b.want("whether the menu has it", b.commands["agents"].can == nil || b.commands["agents"].can(), false)
}

func TestCalled(t *testing.T) {
	for _, c := range []struct {
		app, name string
		want      bool
	}{
		{"Google Chrome", "google chrome", true}, {"Google Chrome", "Chrome", true}, {"chrome", "Google Chrome", true}, {"Google-chrome", "Google Chrome", true},
		{"Safari", "Chrome", false}, {"Chromium", "Chrome", false}, {"msedge", "Microsoft Edge", false}, {"Safari", "", true}, {"", "Safari", false},
	} {
		if got := called(c.app, c.name); got != c.want {
			t.Errorf("%q by %q: %v", c.app, c.name, got)
		}
	}
	others := []string{"msedge", "explorer", "msedge"}
	if got, want := noWindow("Chrome", slices.Clone(others)...).Error(), "there is no window of “Chrome” on the screen, but of explorer, msedge"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
