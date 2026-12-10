package oplog

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestRecord(t *testing.T) {
	l, err := Open(t.TempDir(), "clean", "abc123")
	if err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return time.Date(2026, 12, 10, 3, 8, 0, 0, time.UTC) }
	l.Record(Removed, "/x/y", 1<<30, "")
	l.Record(Skipped, "/x/z", -1, "in use")
	b, _ := os.ReadFile(l.Path())
	want := "2026-12-10T03:08:00Z run=abc123 clean REMOVED /x/y (1.0 GiB)\n" +
		"2026-12-10T03:08:00Z run=abc123 clean SKIPPED /x/z (in use)\n"
	if string(b) != want {
		t.Fatalf("got:\n%s", b)
	}
}

func TestRotate(t *testing.T) {
	l, _ := Open(t.TempDir(), "clean", "r")
	os.WriteFile(l.Path(), []byte(strings.Repeat("x", MaxSize)), 0o644)
	l.Record(Removed, "/a", 1, "")
	if _, err := os.Stat(l.Path() + ".1"); err != nil {
		t.Fatal("not rotated")
	}
}

func TestNilLog(t *testing.T) {
	var l *Log
	if err := l.Record(Removed, "/a", 1, ""); err != nil {
		t.Fatal(err)
	}
}
