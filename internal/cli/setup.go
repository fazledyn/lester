package cli

import (
	"fmt"
	"os"

	"github.com/fazledyn/lester/internal/catalog"

	"github.com/fazledyn/lester/internal/config"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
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
	cfg, err := config.Load(s.dirs.Config)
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
		if s.log, err = oplog.Open(s.dirs.State, cmdName, runID); err != nil {
			fmt.Fprintln(os.Stderr, "warning: operation log unavailable:", err)
			s.log = nil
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

func (s *session) runID() string {
	if s.log != nil {
		return s.log.RunID
	}
	return oplog.NewRunID()
}
