// Package oplog is Lester's append-only operation log:
//
//	2026-12-10T03:08:00Z run=7f3a9c clean REMOVED /path (1.2 GiB)
//
// It rotates to operations.log.1 once it passes MaxSize.
package oplog

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fazledyn/lester/internal/units"
)

const (
	FileName = "operations.log"
	MaxSize  = 5 << 20
)

// Status of one operation.
type Status string

const (
	Removed Status = "REMOVED"
	Skipped Status = "SKIPPED"
	Failed  Status = "FAILED"
	DryRun  Status = "DRYRUN"
	Session Status = "SESSION"
)

// Log writes operation lines for one run.
type Log struct {
	mu    sync.Mutex
	path  string
	RunID string
	cmd   string
	now   func() time.Time
	mem   []string // Memory logs collect lines here instead of a file
	inMem bool
	owner *[2]int // give a newly created log file to this uid/gid
}

// GiveTo makes the log file belong to uid/gid when Lester (running as root
// under sudo) creates it, so the user's normal runs can keep writing it.
func (l *Log) GiveTo(uid, gid int) {
	if l != nil {
		l.owner = &[2]int{uid, gid}
	}
}

// Memory returns a log that keeps lines in memory (see Lines). The elevated
// helper uses it so that it never writes into the user's folders as root;
// the parent appends the lines to the real log.
func Memory(cmd, runID string) *Log {
	return &Log{RunID: runID, cmd: cmd, now: time.Now, inMem: true}
}

// Lines returns what a Memory log collected.
func (l *Log) Lines() []string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.mem...)
}

// Append writes lines produced elsewhere (by the elevated helper). Each is
// reduced to a single line.
func (l *Log) Append(lines []string) {
	if l == nil || len(lines) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var b strings.Builder
	for _, ln := range lines {
		b.WriteString(oneLine(ln) + "\n")
	}
	l.write(b.String())
}

// oneLine escapes line breaks so a file name cannot forge log lines.
func oneLine(s string) string {
	return strings.NewReplacer("\n", `\n`, "\r", `\r`).Replace(s)
}

// NewRunID returns a short random run identifier.
func NewRunID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Open prepares a log in dir for command cmd. A nil *Log is valid and
// discards everything (used when logging is disabled).
func Open(dir, cmd, runID string) (*Log, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if runID == "" {
		runID = NewRunID()
	}
	return &Log{path: filepath.Join(dir, FileName), RunID: runID, cmd: cmd, now: time.Now}, nil
}

// Path is the log file location.
func (l *Log) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Record appends one line. bytes < 0 omits the size.
func (l *Log) Record(st Status, path string, bytes int64, detail string) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.inMem {
		l.rotate()
	}
	extra := ""
	switch {
	case bytes >= 0 && detail != "":
		extra = fmt.Sprintf(" (%s; %s)", units.Bytes(bytes), detail)
	case bytes >= 0:
		extra = fmt.Sprintf(" (%s)", units.Bytes(bytes))
	case detail != "":
		extra = fmt.Sprintf(" (%s)", detail)
	}
	line := oneLine(fmt.Sprintf("%s run=%s %s %s %s%s",
		l.now().UTC().Format(time.RFC3339), l.RunID, l.cmd, st, path, extra))
	if l.inMem {
		l.mem = append(l.mem, line)
		return nil
	}
	return l.write(line + "\n")
}

func (l *Log) write(s string) error {
	if l.inMem {
		return nil
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if l.owner != nil {
		_ = f.Chown(l.owner[0], l.owner[1]) // on the open handle: never follows a link
	}
	_, err = f.WriteString(s)
	return err
}

func (l *Log) rotate() {
	if st, err := os.Stat(l.path); err == nil && st.Size() >= MaxSize {
		_ = os.Rename(l.path, l.path+".1")
	}
}
