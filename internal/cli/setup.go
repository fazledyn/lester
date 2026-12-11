package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"

	"github.com/fazledyn/lester/internal/config"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
	"github.com/fazledyn/lester/internal/tui"
	"github.com/fazledyn/lester/internal/version"
	"golang.org/x/term"
)

// session is everything a cleaning command needs.
type session struct {
	info  *platform.Info
	dirs  platform.Dirs
	cfg   config.Config
	guard *safety.Guard
	log   *oplog.Log
}

// openSession detects the platform and loads config, whitelist and log.
// A broken whitelist aborts: Lester never runs without your protections.
func openSession(cmdName string) (*session, error) {
	return openSessionFor(platform.Detect(), cmdName, "")
}

func openSessionFor(info *platform.Info, cmdName, runID string) (*session, error) {
	s := &session{info: info}
	s.dirs = s.info.Dirs()
	// Under `sudo lester --allow-root`, files Lester creates in the user's
	// home must stay the user's, or later normal runs could not write them.
	uid, gid, underSudo := elevate.Invoker()
	load := config.Load
	if underSudo {
		load = config.Read
	}
	cfg, err := load(s.dirs.Config)
	if err != nil {
		return nil, exitWith(ExitError, "config: %v", err)
	}
	s.cfg = cfg
	wl, err := safety.LoadWhitelist(s.info, s.dirs.Config)
	if err != nil {
		return nil, exitWith(ExitError, "%v", err)
	}
	s.guard = safety.New(s.info, wl)
	if os.Getenv("LESTER_NO_OPLOG") == "" {
		_, statErr := os.Lstat(s.dirs.State)
		if s.log, err = oplog.Open(s.dirs.State, cmdName, runID); err != nil {
			fmt.Fprintln(os.Stderr, "warning: operation log unavailable:", err)
			s.log = nil
		} else if underSudo {
			if os.IsNotExist(statErr) {
				_ = os.Lchown(s.dirs.State, uid, gid) // we just created it
			}
			s.log.GiveTo(uid, gid)
		}
	}
	return s, nil
}

// isTerminal reports whether f is an interactive terminal (not merely a
// character device such as /dev/null).
func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// targets returns the catalog for this machine with the user's settings.
func (s *session) targets() []*catalog.Target {
	ts := catalog.For(s.info, s.cfg.Clean.DisabledTargets)
	catalog.Settings{LogAgeDays: s.cfg.Clean.LogAgeDays, TmpAgeDays: s.cfg.Clean.TmpAgeDays}.Apply(ts)
	return ts
}

// elevSettings is what the elevated helper needs from config and whitelist.
func (s *session) elevSettings() elevate.Settings {
	return elevate.Settings{
		LogAgeDays: s.cfg.Clean.LogAgeDays, TmpAgeDays: s.cfg.Clean.TmpAgeDays,
		DisabledTargets: s.cfg.Clean.DisabledTargets, Whitelist: s.guard.WhitelistPatterns(),
	}
}

func (s *session) runID() string {
	if s.log != nil {
		return s.log.RunID
	}
	return oplog.NewRunID()
}

// interactive reports whether to show the full-screen UI.
func interactive(g *globals) bool {
	return !g.Plain && !g.JSON && !g.Yes && isTerminal(os.Stdin) && isTerminal(os.Stdout)
}

// tuiDeps hands the session to the terminal UI.
func tuiDeps(s *session, g *globals) *tui.Deps {
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return &tui.Deps{
		Info: s.info, Dirs: s.dirs, Guard: s.guard, Log: s.log,
		Targets:    s.targets(),
		NewEngine:  func() *cleaner.Engine { return cleaner.New(s.info, s.guard, s.log) },
		Exe:        exe,
		Version:    version.Get().Version,
		DryRun:     g.DryRun,
		Aggressive: s.cfg.PreselectModerate(),
		ASCII:      s.cfg.UI.ASCII,
		FoldDirs:   s.cfg.Analyze.Fold,
		TopFiles:   s.cfg.Analyze.TopFiles,
		Elev:       s.elevSettings(),
	}
}
