package tui

import (
	"os"
	"runtime"

	"charm.land/lipgloss/v2"
)

// Colours use the terminal's own 16-colour palette, so they follow its
// light or dark theme. Bubble Tea strips them for NO_COLOR / dumb terminals.
var (
	cAccent = lipgloss.Color("6") // cyan
	cDim    = lipgloss.Color("8")
	cOK     = lipgloss.Color("2")
	cWarn   = lipgloss.Color("3")
	cErr    = lipgloss.Color("1")
	cMark   = lipgloss.Color("5")
)

var (
	sTitle    = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sBold     = lipgloss.NewStyle().Bold(true)
	sDim      = lipgloss.NewStyle().Foreground(cDim)
	sOK       = lipgloss.NewStyle().Foreground(cOK)
	sWarn     = lipgloss.NewStyle().Foreground(cWarn)
	sErr      = lipgloss.NewStyle().Foreground(cErr)
	sMark     = lipgloss.NewStyle().Foreground(cMark).Bold(true)
	sCursor   = lipgloss.NewStyle().Reverse(true)
	sBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(0, 1)
	sDialog   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cWarn).Padding(0, 1)
	sHelpKey  = lipgloss.NewStyle().Foreground(cAccent)
	sHelpDesc = lipgloss.NewStyle().Foreground(cDim)
)

// glyphs hold the characters that need an ASCII fallback.
type glyphs struct {
	Cursor, Open, Closed, BarFull, BarEmpty, Lock, Warn, Shield, Ellipsis, AtMost string
	Spinner                                                                       []string
}

var unicodeGlyphs = glyphs{
	Cursor: "▸", Open: "▾", Closed: "▸", BarFull: "█", BarEmpty: "░",
	Lock: "admin", Warn: "!", Shield: "protected", Ellipsis: "…", AtMost: "≤",
	Spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
}

var asciiGlyphs = glyphs{
	Cursor: ">", Open: "v", Closed: ">", BarFull: "#", BarEmpty: ".",
	Lock: "admin", Warn: "!", Shield: "protected", Ellipsis: "...", AtMost: "<=",
	Spinner: []string{"|", "/", "-", "\\"},
}

// pickGlyphs chooses ASCII for dumb terminals, the legacy Windows console
// and when the user asks for it.
func pickGlyphs(forceASCII bool) glyphs {
	term := os.Getenv("TERM")
	// The classic Windows console host (conhost) with its default fonts lacks
	// box-drawing and braille glyphs. Windows Terminal sets WT_SESSION, VS
	// Code sets TERM_PROGRAM, and mintty/Git Bash set TERM.
	legacyConsole := runtime.GOOS == "windows" && os.Getenv("WT_SESSION") == "" &&
		os.Getenv("TERM_PROGRAM") == "" && term == "" && os.Getenv("ConEmuANSI") != "ON"
	if forceASCII || term == "dumb" || legacyConsole {
		return asciiGlyphs
	}
	return unicodeGlyphs
}
