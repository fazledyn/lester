package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/fazledyn/lester/internal/analyzer"
	"github.com/fazledyn/lester/internal/units"
)

type menuItem struct {
	key, name, desc string
	open            func(*Deps) screen
}

type menu struct {
	d     *Deps
	items []menuItem
	sc    scroller
	disk  string
}

func newMenu(d *Deps) *menu {
	m := &menu{d: d, items: []menuItem{
		{"1", "Clean", "Free up caches, logs and trash", func(d *Deps) screen { return newClean(d) }},
		{"2", "Analyze", "Explore what is using disk space", func(d *Deps) screen { return newAnalyze(d, d.Info.Home) }},
		{"3", "About", "Platform, permissions and Lester's paths", func(d *Deps) screen { return newAbout(d) }},
	}}
	if total, free, err := analyzer.DiskUsage(d.Info.Home); err == nil {
		m.disk = fmt.Sprintf("%s free of %s", units.Bytes(free), units.Bytes(total))
	}
	return m
}

func (m *menu) Init() tea.Cmd { return nil }
func (m *menu) Title() string { return "" }
func (m *menu) Keys() [][2]string {
	return [][2]string{{"↑/↓", "move"}, {"enter", "select"}, {"1-3", "jump"}, {"q", "quit"}}
}

func (m *menu) Update(msg tea.Msg) (screen, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	key := k.String()
	if m.sc.move(key, len(m.items), 1) {
		return m, nil
	}
	switch key {
	case "q", "esc":
		return m, pop
	case "enter", "right", "l":
		return m, push(m.items[m.sc.cursor].open(m.d))
	}
	for i, it := range m.items {
		if key == it.key {
			m.sc.cursor = i
			return m, push(it.open(m.d))
		}
	}
	return m, nil
}

func (m *menu) View(width, height int) string {
	g := pickGlyphs(m.d.ASCII)
	info := m.d.Info.Pretty()
	if m.disk != "" {
		info += " · " + m.disk
	}
	var b strings.Builder
	b.WriteString(sBox.Render(sTitle.Render("Lester") + "  " + sDim.Render(m.d.Version) + "\n" + info))
	b.WriteString("\n\n")
	for i, it := range m.items {
		cursor := "  "
		line := sHelpKey.Render(it.key) + "  " + padRight(sBold.Render(" "+it.name+" "), 11) + sDim.Render(it.desc)
		if i == m.sc.cursor {
			cursor = sTitle.Render(g.Cursor + " ")
			line = sHelpKey.Render(it.key) + "  " + padRight(sCursor.Render(" "+it.name+" "), 11) + it.desc
		}
		b.WriteString("  " + cursor + line + "\n")
	}
	b.WriteString("\n" + sDim.Render("  Tip: every command also works without the menu; see 'lester --help'."))
	return lipgloss.NewStyle().MaxWidth(width).Render(b.String())
}

// about shows what Lester detected (the same facts as 'lester doctor').
type about struct{ d *Deps }

func newAbout(d *Deps) *about      { return &about{d} }
func (a *about) Init() tea.Cmd     { return nil }
func (a *about) Title() string     { return "About" }
func (a *about) Keys() [][2]string { return [][2]string{{"esc", "back"}} }
func (a *about) Update(msg tea.Msg) (screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc", "q", "enter", "left", "h", "backspace":
			return a, pop
		}
	}
	return a, nil
}

func (a *about) View(width, height int) string {
	i := a.d.Info
	yn := func(b bool) string {
		if b {
			return sOK.Render("yes")
		}
		return sDim.Render("no")
	}
	rows := [][2]string{
		{"Version", a.d.Version},
		{"System", i.Pretty()},
	}
	if i.Distro != "" {
		rows = append(rows, [2]string{"Distro", i.Distro + " (" + i.DistroLike + ")"})
	}
	if i.IsWSL {
		rows = append(rows, [2]string{"WSL distro", i.WSLDistro})
	}
	rows = append(rows,
		[2]string{"Home", i.Home},
		[2]string{"Package managers", strings.Join(i.PkgMgrs, ", ")},
		[2]string{"Running elevated", yn(i.IsElevated)},
		[2]string{"Can elevate", yn(i.CanElevate)},
		[2]string{"Config", a.d.Dirs.Config},
		[2]string{"Operation log", a.d.Log.Path()},
	)
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(cut(fmt.Sprintf("  %s %s", sDim.Render(fmt.Sprintf("%-18s", r[0])), r[1]), width) + "\n")
	}
	return b.String()
}
