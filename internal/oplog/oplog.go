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
	l.rotate()
	extra := ""
	switch {
	case bytes >= 0 && detail != "":
		extra = fmt.Sprintf(" (%s; %s)", units.Bytes(bytes), detail)
	case bytes >= 0:
		extra = fmt.Sprintf(" (%s)", units.Bytes(bytes))
	case detail != "":
		extra = fmt.Sprintf(" (%s)", detail)
	}
	line := fmt.Sprintf("%s run=%s %s %s %s%s\n",
		l.now().UTC().Format(time.RFC3339), l.RunID, l.cmd, st, path, extra)
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line)
	return err
}

func (l *Log) rotate() {
	if st, err := os.Stat(l.path); err == nil && st.Size() >= MaxSize {
		_ = os.Rename(l.path, l.path+".1")
	}
}
