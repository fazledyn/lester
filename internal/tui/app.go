// Package tui is Lester's keyboard-driven terminal interface (PLAN.md §11):
// a main menu, the clean flow and the disk-usage explorer.
package tui

import (
	"errors"
	"reflect"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

// Deps is everything the screens need from the rest of Lester.
type Deps struct {
	Info      *platform.Info
	Dirs      platform.Dirs
	Guard     *safety.Guard
	Log       *oplog.Log
	Targets   []*catalog.Target
	NewEngine func() *cleaner.Engine
	Exe       string // this binary, for the elevated helper
	Version   string

	DryRun     bool
	Aggressive bool
	Extreme    bool // preselect Extreme items (--extreme)
	ASCII      bool
	FoldDirs   []string
	TopFiles   int

	// Selection overrides for `lester clean --only/--no-elevate`.
	Only      []string
	NoElevate bool
	failed    bool             // set by the clean screen when an item failed
	Elev      elevate.Settings // config and whitelist for the elevated helper
}

// screen is one page of the UI.
type screen interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (screen, tea.Cmd)
	// View renders the body for the given size (header and footer excluded).
	View(width, height int) string
	Title() string
	Keys() [][2]string // footer key help
}

// Navigation messages.
type (
	pushMsg struct{ s screen }
	popMsg  struct{}
	tickMsg time.Time
)

func push(s screen) tea.Cmd { return func() tea.Msg { return pushMsg{s} } }
func pop() tea.Msg          { return popMsg{} }

// tick drives spinners while something runs.
func tick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

const minWidth, minHeight = 60, 15

type app struct {
	deps   *Deps
	g      glyphs
	stack  []screen
	width  int
	height int

	stopping    bool // ctrl+c pressed while busy: quit once the work stops
	interrupted bool
}

func newApp(d *Deps, first screen) *app {
	return &app{deps: d, g: pickGlyphs(d.ASCII), stack: []screen{first}, width: 100, height: 30}
}

// ownedMsg is a message produced by a screen's command, addressed back to
// that screen. Background work can finish after its screen was closed (or
// after a new screen of the same kind opened); such results are dropped,
// never delivered to whatever happens to be on top.
type ownedMsg struct {
	owner screen
	msg   tea.Msg
}

// busy screens are doing something that must not be cut off (deleting
// files). ctrl+c asks them to stop and waits; a second ctrl+c quits anyway.
type busy interface {
	Busy() bool
	Stop()
}

// wrap tags the messages cmd produces with their owner. Bubble Tea's own
// messages (quit, exec, ...) and screen-stack changes pass through.
func wrap(owner screen, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		switch m := msg.(type) {
		case nil, pushMsg, popMsg:
			return msg
		case tea.BatchMsg:
			out := make(tea.BatchMsg, len(m))
			for i, c := range m {
				out[i] = wrap(owner, c)
			}
			return out
		}
		if strings.HasPrefix(reflect.TypeOf(msg).PkgPath(), "charm.land/bubbletea") {
			return msg
		}
		return ownedMsg{owner, msg}
	}
}

func (a *app) Init() tea.Cmd { return wrap(a.top(), a.top().Init()) }

func (a *app) top() screen { return a.stack[len(a.stack)-1] }

func (a *app) index(s screen) int {
	for i, x := range a.stack {
		if x == s {
			return i
		}
	}
	return -1
}

// deliver hands msg to the screen at index i.
func (a *app) deliver(i int, msg tea.Msg) tea.Cmd {
	s, cmd := a.stack[i].Update(msg)
	a.stack[i] = s
	return wrap(s, cmd)
}

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := a.update(msg)
	if a.stopping {
		if b, ok := a.top().(busy); !ok || !b.Busy() {
			return model, tea.Quit
		}
	}
	return model, cmd
}

func (a *app) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		return a, nil
	case tea.KeyPressMsg:
		if m.String() == "ctrl+c" {
			if b, ok := a.top().(busy); ok && b.Busy() && !a.stopping {
				a.stopping = true // finish the current file, then quit
				b.Stop()
				return a, nil
			}
			a.interrupted = true
			return a, tea.Quit
		}
	case ownedMsg:
		i := a.index(m.owner)
		inner, next := m.msg, tea.Cmd(nil)
		if c, ok := inner.(chanMsg); ok {
			inner, next = c.msg, c.next
		}
		if i < 0 {
			return a, wrap(m.owner, next) // owner is gone: keep draining, drop the message
		}
		return a, tea.Batch(a.deliver(i, inner), wrap(m.owner, next))
	case pushMsg:
		a.stack = append(a.stack, m.s)
		return a, wrap(m.s, m.s.Init())
	case popMsg:
		if len(a.stack) == 1 {
			return a, tea.Quit // keep the last screen: it is drawn once more on the way out
		}
		a.stack = a.stack[:len(a.stack)-1]
		return a, wrap(a.top(), a.top().Init())
	}
	return a, a.deliver(len(a.stack)-1, msg)
}

func (a *app) View() tea.View {
	v := tea.NewView(a.render())
	v.AltScreen = true
	v.WindowTitle = "Lester"
	return v
}

func (a *app) render() string {
	if a.width < minWidth || a.height < minHeight {
		return "Terminal too small for Lester.\nPlease enlarge it to at least 60×15, or press ctrl+c to quit."
	}
	s := a.top()
	crumbs := []string{"Lester"}
	for _, x := range a.stack {
		if t := x.Title(); t != "" {
			crumbs = append(crumbs, t)
		}
	}
	header := sTitle.Render(" "+strings.Join(crumbs, " › ")) + sDim.Render("  "+a.deps.Info.Pretty())
	if a.deps.DryRun {
		header += "  " + sWarn.Render("[dry run]")
	}
	if a.stopping {
		header += "  " + sErr.Render("stopping after the current file… (ctrl+c again to quit now)")
	}
	footer := helpLine(s.Keys(), a.width)
	bodyH := a.height - 3
	body := s.View(a.width, bodyH)
	body = fitHeight(body, bodyH)
	return lipgloss.JoinVertical(lipgloss.Left, header, rule(a.width, a.g), body, footer)
}

// Run starts the UI on the main menu.
func Run(d *Deps) error { return run(d, newMenu(d)) }

// RunClean starts the UI directly in the clean flow.
func RunClean(d *Deps) error { return run(d, newClean(d)) }

// RunAnalyze starts the UI directly in the explorer at path.
func RunAnalyze(d *Deps, path string) error { return run(d, newAnalyze(d, path)) }

// ErrInterrupted and ErrSomeFailed report how an interactive run ended,
// so the CLI can set its exit code.
var (
	ErrInterrupted = errors.New("interrupted")
	ErrSomeFailed  = errors.New("some items failed")
)

func run(d *Deps, first screen) error {
	a := newApp(d, first)
	if _, err := tea.NewProgram(a).Run(); err != nil {
		return err
	}
	if a.interrupted || a.stopping {
		return ErrInterrupted
	}
	if d.failed {
		return ErrSomeFailed
	}
	return nil
}
