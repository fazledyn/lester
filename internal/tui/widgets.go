package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/fazledyn/lester/internal/units"
)

func rule(width int, g glyphs) string {
	ch := "─"
	if g.BarFull == "#" {
		ch = "-"
	}
	return sDim.Render(strings.Repeat(ch, max(width, 0)))
}

func helpLine(keys [][2]string, width int) string {
	var parts []string
	for _, k := range keys {
		parts = append(parts, sHelpKey.Render(k[0])+" "+sHelpDesc.Render(k[1]))
	}
	return ansi.Truncate(" "+strings.Join(parts, sDim.Render(" · ")), width, "…")
}

// fitHeight pads or cuts s to exactly h lines.
func fitHeight(s string, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// cut truncates a (possibly styled) line to width cells.
func cut(s string, width int) string { return ansi.Truncate(s, max(width, 0), "…") }

// padRight pads a styled string to width cells.
func padRight(s string, width int) string {
	if w := lipgloss.Width(s); w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

func bar(n, total int64, width int, g glyphs) string {
	full := 0
	if total > 0 {
		full = int(float64(width)*float64(n)/float64(total) + 0.5)
	}
	full = min(max(full, 0), width)
	return sTitle.Render(strings.Repeat(g.BarFull, full)) + sDim.Render(strings.Repeat(g.BarEmpty, width-full))
}

func size(n int64) string {
	if n < 0 {
		return "unknown"
	}
	return units.Bytes(n)
}

func pct(n, total int64) string {
	if total <= 0 {
		return "    "
	}
	return fmt.Sprintf("%4.1f%%", 100*float64(n)/float64(total))
}

// scroller keeps a cursor visible in a window of rows.
type scroller struct{ cursor, offset int }

func (s *scroller) clamp(n int) {
	if s.cursor >= n {
		s.cursor = n - 1
	}
	if s.cursor < 0 {
		s.cursor = 0
	}
}

// window returns the visible [from, to) range for height rows.
func (s *scroller) window(n, height int) (int, int) {
	s.clamp(n)
	if height < 1 {
		height = 1
	}
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+height {
		s.offset = s.cursor - height + 1
	}
	if s.offset > max(n-height, 0) {
		s.offset = max(n-height, 0)
	}
	return s.offset, min(s.offset+height, n)
}

// move handles the common navigation keys; it reports whether it did.
func (s *scroller) move(key string, n, page int) bool {
	switch key {
	case "up", "k":
		s.cursor--
	case "down", "j":
		s.cursor++
	case "pgup", "ctrl+b":
		s.cursor -= max(page, 1)
	case "pgdown", "ctrl+f":
		s.cursor += max(page, 1)
	case "home", "g":
		s.cursor = 0
	case "end", "G":
		s.cursor = n - 1
	default:
		return false
	}
	s.clamp(n)
	return true
}

// drain delivers every message from a background goroutine's channel,
// re-arming itself after each one until the channel closes.
func drain(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return chanMsg{msg: msg, next: drain(ch)}
	}
}

// chanMsg carries one message plus the command that keeps listening. The
// app unwraps it before the screen sees it.
type chanMsg struct {
	msg  tea.Msg
	next tea.Cmd
}

// pager scrolls a block of text without a cursor (review and summary).
type pager struct{ offset, n, h int }

func (p *pager) key(k string) bool {
	switch k {
	case "up", "k":
		p.offset--
	case "down", "j":
		p.offset++
	case "pgup":
		p.offset -= max(p.h-1, 1)
	case "pgdown", "space":
		p.offset += max(p.h-1, 1)
	case "home", "g":
		p.offset = 0
	case "end", "G":
		p.offset = p.n
	default:
		return false
	}
	return true
}

// render shows lines[offset:offset+h], remembering sizes for key().
func (p *pager) render(lines []string, h int) string {
	p.n, p.h = len(lines), max(h, 1)
	p.offset = min(max(p.offset, 0), max(p.n-p.h, 0))
	end := min(p.offset+p.h, p.n)
	out := strings.Join(lines[p.offset:end], "\n")
	if end < p.n {
		out += "\n" + sDim.Render(fmt.Sprintf("  ↓ %d more", p.n-end))
	}
	return out
}
