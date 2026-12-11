// Package tui is Lester's keyboard-driven terminal interface (PLAN.md §11):
// a main menu, the clean flow and the disk-usage explorer.
package tui

import (
	"context"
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
	ASCII      bool
	FoldDirs   []string
	TopFiles   int

	// Selection overrides for `lester clean --only/--no-elevate`.
	Only      []string
	NoElevate bool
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
	cancel context.CancelFunc
}

func newApp(d *Deps, first screen) *app {
	return &app{deps: d, g: pickGlyphs(d.ASCII), stack: []screen{first}, width: 100, height: 30}
}

func (a *app) Init() tea.Cmd { return a.top().Init() }

func (a *app) top() screen { return a.stack[len(a.stack)-1] }

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		return a, nil
	case tea.KeyPressMsg:
		if m.String() == "ctrl+c" {
			return a, tea.Quit
		}
	case chanMsg:
		s, cmd := a.top().Update(m.msg)
		a.stack[len(a.stack)-1] = s
		return a, tea.Batch(cmd, m.next)
	case pushMsg:
		a.stack = append(a.stack, m.s)
		return a, m.s.Init()
	case popMsg:
		if len(a.stack) == 1 {
			return a, tea.Quit // keep the last screen: it is drawn once more on the way out
		}
		a.stack = a.stack[:len(a.stack)-1]
		return a, a.top().Init()
	}
	s, cmd := a.top().Update(msg)
	a.stack[len(a.stack)-1] = s
	return a, cmd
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

func run(d *Deps, first screen) error {
	_, err := tea.NewProgram(newApp(d, first)).Run()
	return err
}
