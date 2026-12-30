package main

import (
	"context"
	crypto "crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/leaanthony/pair/app/internal/document"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// An agent, such as Claude Code, can make a clip step by step. It works an app with tools of its
// own, and tells this one by MCP when to take each step, so that light and dark have the same in
// every picture. Someone has to turn that on first. It goes over HTTP, on this computer only, and
// the address has a secret in it: whoever knows that can have pictures of the screen taken.

// access is how agents reach the app.
type access struct {
	On     bool   `json:"on,omitempty"`
	Port   int    `json:"port,omitempty"`
	Secret string `json:"secret,omitempty"`
}

func (k access) address() string { return fmt.Sprintf("http://127.0.0.1:%d/mcp/%s", k.Port, k.Secret) }

// agents belongs to the UI thread, but for the tools.
type agents struct {
	s      *studio
	server *http.Server // nil while it is off

	open  *ui.Property[bool] // the dialog about them
	state *ui.Property[string]
	line  *ui.Property[string]
}

func newAgents(s *studio) agents {
	return agents{s: s, open: ui.NewProperty(false), state: ui.NewProperty(""), line: ui.NewProperty("")}
}

// start is for when the app does.
func (a *agents) start() {
	k := &a.s.kept.Agents
	if !k.On {
		return
	}
	was := *k
	if err := a.listen(); err != nil {
		a.s.tell(err)
		return
	}
	if *k != was {
		a.s.keep()
		a.s.noted.show("Another app has the address for agents, so they need a new one", "bot", "Show", a.ask)
	}
}

func (a *agents) stop() {
	if a.server != nil {
		_ = a.server.Close()
		a.server = nil
	}
}

// listen has the server answer where the settings say, or at a port that is free if that one isn't.
func (a *agents) listen() error {
	k := &a.s.kept.Agents
	if k.Secret == "" {
		k.Secret = crypto.Text()
	}
	port := k.Port
	for range 20 {
		if port == 0 {
			port = 20000 + rand.IntN(12000) // no system gives those to an app that asks for any
		}
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			port = 0
			continue
		}
		k.Port = port
		a.server = &http.Server{Handler: a.handler(k.Secret), ReadHeaderTimeout: 10 * time.Second}
		go func(server *http.Server) { _ = server.Serve(l) }(a.server)
		return nil
	}
	return errors.New("there is no place on this computer for agents to connect to")
}

// handler answers those that know the secret. A web page can't, whatever it asks for.
func (a *agents) handler(secret string) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "pair-studio", Title: "PAIR Studio", Version: version}, &mcp.ServerOptions{Instructions: `PAIR Studio records a clip of an app step by step, in its light and in its dark theme. ` +
		`Call start, and then step for how the app looks before you do anything. Then do one thing in the app with your own tools and call step again, and so on. Call finish at the end. ` +
		`Each step swaps the theme of the whole desktop and back. Leave the computer alone until step has returned, or the two themes don't show the same.`})
	no := false
	hints := &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no}
	starts, _ := jsonschema.For[startsWith](nil)
	starts.Properties["theme"].Enum = []any{"both", "light", "dark"}
	mcp.AddTool(server, &mcp.Tool{Name: "start", Annotations: hints, InputSchema: starts,
		Description: "Start a clip of a window. Nothing is recorded until you call step."}, a.starts)
	mcp.AddTool(server, &mcp.Tool{Name: "step", Annotations: hints,
		Description: "Take the next picture of the clip, in each of its themes. Call it when the app has done what you asked it to. It waits for the window to rest, and returns once the picture is taken."}, a.steps)
	mcp.AddTool(server, &mcp.Tool{Name: "finish", Annotations: hints,
		Description: "End the clip. It is in PAIR Studio then, where the person can look at it, trim it and save it."}, a.finishes)
	tools := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	path := []byte("/mcp/" + secret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.URL.Path), path) != 1 {
			http.NotFound(w, r)
			return
		}
		tools.ServeHTTP(w, r)
	})
}

type startsWith struct {
	App   string `json:"app,omitempty" jsonschema:"The app whose window to record, as the system calls it, such as Google Chrome. It is the one of its windows that is furthest in front, and it has to be on the screen. If you leave this out, it is whatever window is in front, which can be your own."`
	Theme string `json:"theme,omitempty" jsonschema:"The themes to record. Both, if you leave it out."`
	Menus bool   `json:"menus,omitempty" jsonschema:"Record the place on the screen where the window is, with everything that is over it. Use it for menus and dialogs that the app has in windows of their own. Nothing else may cover the window then."`
}

func (a *agents) starts(_ context.Context, _ *mcp.CallToolRequest, in startsWith) (*mcp.CallToolResult, any, error) {
	s := a.s
	if s.camera.take == nil || s.camera.chosen {
		return nil, nil, errors.New("PAIR Studio can't record on this desktop")
	}
	wants := map[string]wish{"": s.anyWish(), "both": inBoth, "light": inLight, "dark": inDark}[in.Theme]
	if wants != asItIs && s.camera.setDark == nil {
		return nil, nil, errors.New("PAIR Studio can't swap the theme of this desktop. Leave the theme out, and it records the one that is there")
	}
	of, err := s.camera.front(in.App)
	if err != nil {
		return nil, nil, err
	}
	if in.Menus {
		if s.camera.room == nil {
			return nil, nil, errors.New("PAIR Studio can only record whole windows on this computer")
		}
		of = aim{part: true, mixed: true, app: of.app, at: of.at}
	}
	err = s.stepwise(of, wants, true)
	if errors.Is(err, errNotAllowed) {
		err = errors.New("PAIR Studio may not take pictures of other windows yet. The person at the computer has to allow that first")
	}
	if err != nil {
		return nil, nil, err
	}
	return says("The clip is of %s, %d × %d on the screen. Call step for how it looks now.", document.Quoted(of.app), of.at.Dx(), of.at.Dy()), nil, nil
}

type stepsWith struct {
	Seconds float64 `json:"seconds,omitempty" jsonschema:"How long the clip shows this picture. It is 1 if you leave it out. Use about 0.1 for each of many small steps, such as typing a few letters at a time or scrolling a little, and more for what takes a while to read."`
}

const leastStep, mostStep = 20, 60_000 // milliseconds

func (a *agents) steps(_ context.Context, _ *mcp.CallToolRequest, in stepsWith) (*mcp.CallToolResult, any, error) {
	lasts := stepLasts
	if in.Seconds > 0 {
		lasts = int(max(leastStep, min(in.Seconds*1000, mostStep)))
	}
	a.s.eye.Lock() // after one that someone takes by hand
	now, err := a.s.nextStep(lasts)
	a.s.eye.Unlock()
	if err != nil {
		return nil, nil, err
	}
	more := ""
	switch {
	case now.same:
		more = " It looks like the one before, so that one lasts longer."
	case now.places > 0:
		more = " Light and dark differ in " + count(now.places, "place") + " by more than their colours. Something may have moved in between."
	}
	return says("Step %d is taken. The clip is %s long now.%s", now.n, brief(now.long), more), nil, nil
}

type finishesWith struct {
	Discard bool `json:"discard,omitempty" jsonschema:"Throw the clip away."`
}

func (a *agents) finishes(ctx context.Context, _ *mcp.CallToolRequest, in finishesWith) (*mcp.CallToolResult, any, error) {
	did := finish
	if in.Discard {
		did = discard
	}
	select {
	case m := <-a.s.lastStep(did):
		switch {
		case m.err != nil:
			return nil, nil, m.err
		case in.Discard:
			return says("The clip is gone."), nil, nil
		}
		return says("The clip is %s in PAIR Studio, with %s in %s. It is not saved yet: the person can look at it there, trim it and save it.",
			document.Quoted(m.im.Name), count(m.r.steps, "step"), brief(m.r.long)), nil, nil
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

func says(text string, of ...any) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(text, of...)}}}
}

// ask opens the dialog.
func (a *agents) ask() {
	a.follow()
	a.open.Set(true)
}

// follow has the dialog say how things are.
func (a *agents) follow() {
	a.state.Set("Agents can't record")
	a.line.Set("")
	if a.server != nil {
		a.state.Set("Agents can record")
		a.line.Set("Whoever has the address can take pictures of your screen.")
	}
}

// turn lets agents record from now on, or no longer.
func (a *agents) turn() {
	on := a.server == nil
	if !on {
		a.stop()
	} else if err := a.listen(); err != nil {
		a.line.Set(sentence(err))
		return
	}
	a.s.kept.Agents.On = on
	a.s.keep()
	a.follow()
}

// copies puts something for an agent on the clipboard.
func (a *agents) copies(text, then string) {
	err := errors.New("there is no clipboard here")
	if board := a.s.view.UI.Clipboard; board != nil {
		err = board.WriteText(text)
	}
	if err != nil {
		then = sentence(err)
	}
	a.line.Set(then)
}

// view is the dialog.
func (a *agents) view() ui.Element {
	row := func(id string, what ui.Element, look func() face, press func()) ui.Element {
		return ui.FlexRow(what.FontSize(14).Weight(560), ui.FlexRow().Grow(1), panelPill(id, 150, 34, look, press)).ID(id + "-row").Gap(8).Align(ui.AlignCenter)
	}
	copies := func(label string) func() face {
		return func() face { return face{text: label, icon: "copy", kind: quiet, off: a.server == nil} }
	}
	return ui.Dialog(ui.FlexColumn(
		row("agents-turn", ui.Text("").BindText(a.state).ID("agents-state"), func() face {
			if a.server != nil {
				return face{text: "Turn Off", kind: quiet}
			}
			return face{text: "Turn On", kind: hot}
		}, a.turn),
		row("agents-command", ui.Text("For Claude Code"), copies("Copy Command"), func() {
			a.copies("claude mcp add --scope user --transport http pair-studio "+a.s.kept.Agents.address(), "Copied. Run it once in a terminal.")
		}),
		row("agents-address", ui.Text("For any other"), copies("Copy Address"), func() {
			a.copies(a.s.kept.Agents.address(), "Copied. It is an MCP server, over HTTP.")
		}),
		ui.Text("").BindText(a.line).ID("agents-line").FontSize(13).Weight(560).Height(ui.Px(20)),
		ui.FlexRow(pill("agents-done", 0, 36, still("Done", "", hot), func() { a.open.Set(false) })).ID("agents-buttons").Justify(ui.JustifyEnd),
	).ID("agents-rows").Gap(8)).ID("agents").BindTitle(ui.NewProperty("Agents")).
		BindDescription(ui.NewProperty("An agent can work your app and record it step by step, in light and dark.")).BindOpen(a.open)
}
