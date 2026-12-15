package tui

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/fazledyn/lester/internal/analyzer"
	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

func key(k string) tea.KeyPressMsg {
	switch k {
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

func testDeps(t *testing.T, home string) *Deps {
	info := platform.Fake(runtime.GOOS, home, map[string]string{})
	g := safety.New(info, nil)
	return &Deps{
		Info: info, Guard: g, Version: "test", DryRun: true,
		NewEngine: func() *cleaner.Engine {
			e := cleaner.New(info, g, nil)
			e.Running = func(context.Context) map[string]bool { return nil }
			return e
		},
	}
}

func plain(s string) string { return ansi.Strip(s) }

// send feeds msg to the app and follows push/pop/chan messages.
func send(a *app, msg tea.Msg) {
	_, cmd := a.Update(msg)
	for cmd != nil {
		m := cmd()
		switch m.(type) {
		case pushMsg, popMsg:
			_, cmd = a.Update(m)
		default:
			cmd = nil
		}
	}
}

func TestMenuNavigation(t *testing.T) {
	d := testDeps(t, t.TempDir())
	a := newApp(d, newMenu(d))
	out := plain(a.render())
	for _, want := range []string{"Clean", "Analyze", "About", "test"} {
		if !strings.Contains(out, want) {
			t.Fatalf("menu missing %q:\n%s", want, out)
		}
	}
	send(a, key("3"))
	if _, ok := a.top().(*about); !ok {
		t.Fatalf("3 should open About, got %T", a.top())
	}
	send(a, key("esc"))
	if _, ok := a.top().(*menu); !ok {
		t.Fatalf("esc should return to the menu, got %T", a.top())
	}
	if _, cmd := a.Update(key("q")); cmd == nil {
		t.Fatal("q on the menu should quit")
	}
}

func TestTooSmall(t *testing.T) {
	d := testDeps(t, t.TempDir())
	a := newApp(d, newMenu(d))
	a.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	if !strings.Contains(a.render(), "too small") {
		t.Fatal("expected size warning")
	}
}

func fakeResults() []*cleaner.Result {
	mk := func(id string, bytes int64, sel bool) *cleaner.Result {
		tg := catalog.ByID(id)
		return &cleaner.Result{Target: tg, ID: id, Name: tg.Name, Category: string(tg.Category), Risk: tg.Risk, Root: tg.Root, Hint: tg.Hint, Bytes: bytes, Selected: sel}
	}
	return []*cleaner.Result{
		mk("dev.pip", 2<<20, true),
		mk("dev.maven", 5<<20, false),
		mk("dev.huggingface", 9<<20, false),
		mk("linux.apt", 1<<20, false),
	}
}

func TestCleanSelectFlow(t *testing.T) {
	d := testDeps(t, t.TempDir())
	m := newClean(d)
	m.started = true
	var s screen = m
	s, _ = s.Update(scanDoneMsg{fakeResults()})
	out := plain(s.View(100, 25))
	for _, want := range []string{"Developer tools", "pip cache", "moderate", "admin", "Selected: 2.0 MiB in 1 item"} {
		if !strings.Contains(out, want) {
			t.Fatalf("select view missing %q:\n%s", want, out)
		}
	}
	// rows: [devtools hdr, pip, maven, hf, packages hdr, apt]
	s, _ = s.Update(key("down"))
	s, _ = s.Update(key("down"))
	s, _ = s.Update(key("space")) // tick maven
	if !m.results[1].Selected {
		t.Fatal("space should tick maven")
	}
	s, _ = s.Update(key("down"))
	s, _ = s.Update(key("space")) // the info-only item cannot be ticked
	if m.results[2].Selected || !strings.Contains(plain(s.View(100, 25)), "information only") {
		t.Fatal("hint item must not be selectable")
	}
	s, _ = s.Update(key("n"))
	s, _ = s.Update(key("enter"))
	if m.phase != phSelect || !strings.Contains(plain(s.View(100, 25)), "Nothing selected") {
		t.Fatal("enter with nothing selected should stay and explain")
	}
	s, _ = s.Update(key("A")) // safe + moderate, but not admin items
	if !m.results[0].Selected || !m.results[1].Selected || m.results[3].Selected {
		t.Fatalf("A selection wrong: %v %v %v", m.results[0].Selected, m.results[1].Selected, m.results[3].Selected)
	}
	s, _ = s.Update(key("enter"))
	if m.phase != phReview || !strings.Contains(plain(s.View(100, 25)), "Dry run: nothing will be deleted") {
		t.Fatalf("expected review:\n%s", plain(s.View(100, 25)))
	}
	s, _ = s.Update(key("b"))
	if m.phase != phReview {
		t.Fatal("keys right after a phase change must be ignored")
	}
	m.keysAfter = time.Time{}
	s, _ = s.Update(key("b"))
	if m.phase != phSelect {
		t.Fatal("b should go back to selection")
	}
	// Collapse the category with left, expand with right.
	m.sc.cursor = 1
	s.Update(key("left"))
	if len(m.rows) != 3 || m.rows[m.sc.cursor].r != nil {
		t.Fatalf("collapse failed: %d rows", len(m.rows))
	}
}

func TestCleanDoneView(t *testing.T) {
	d := testDeps(t, t.TempDir())
	m := newClean(d)
	m.started = true
	m.results = fakeResults()
	m.order = m.results[:2]
	m.Update(userDoneMsg{[]cleaner.Outcome{{ID: "dev.pip", Status: "DRYRUN", Freed: 2 << 20}, {ID: "dev.maven", Status: "FAILED", Errors: []string{"boom"}}}})
	out := plain(m.View(100, 25))
	for _, want := range []string{"Would free 2.0 MiB", "DRYRUN", "FAILED", "boom"} {
		if !strings.Contains(out, want) {
			t.Fatalf("done view missing %q:\n%s", want, out)
		}
	}
}

func TestAnalyzeBrowseAndDelete(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	for rel, n := range map[string]int{"big/a.bin": 400_000, "small/b.txt": 1_000, "proj/node_modules/x.js": 50_000} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, n), 0o644)
	}
	d := testDeps(t, filepath.Dir(root))
	d.DryRun = false
	m := newAnalyze(d, root)
	m.started = true
	res, err := analyzer.Scan(context.Background(), root, analyzer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var s screen = m
	s, _ = s.Update(azDoneMsg{res: res})
	out := plain(s.View(100, 20))
	if !strings.Contains(out, "big/") || !strings.Contains(out, "proj/") || !strings.Contains(out, "small/") {
		t.Fatalf("list view:\n%s", out)
	}
	s, _ = s.Update(key("enter")) // into big/
	if m.cur.Name != "big" {
		t.Fatalf("enter: cur=%s", m.cur.Name)
	}
	s, _ = s.Update(key("left"))
	if m.cur != res.Root || m.visible()[m.sc.cursor].Name != "big" {
		t.Fatal("left should return with the cursor on big/")
	}
	s, _ = s.Update(key("space"))
	if len(m.marks) != 1 {
		t.Fatal("space should mark")
	}
	s, _ = s.Update(key("d"))
	if m.confirm == nil || len(m.confirm.nodes) != 1 || !strings.Contains(plain(s.View(100, 20)), "Permanently delete 1 item") {
		t.Fatalf("confirm dialog:\n%s", plain(s.View(100, 20)))
	}
	_, cmd := s.Update(key("y"))
	// Run the background delete synchronously and deliver its result.
	for _, c := range flatten(cmd) {
		if msg, ok := c().(azDeletedMsg); ok {
			s.Update(msg)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "big")); !os.IsNotExist(err) {
		t.Fatal("big/ should be deleted")
	}
	if !strings.Contains(m.toast, "Deleted 1 item") || len(m.marks) != 0 || res.Root.Apparent != 51_000 {
		t.Fatalf("after delete: toast=%q marks=%d apparent=%d", m.toast, len(m.marks), res.Root.Apparent)
	}
	// The scan root itself is protected.
	m.askDelete(res.Root)
	if len(m.confirm.nodes) != 0 || len(m.confirm.protected) != 1 {
		t.Fatal("scan root must be refused")
	}
}

// flatten expands a (possibly batched) command into its parts, skipping
// tick commands that would sleep.
func flatten(cmd tea.Cmd) []tea.Cmd {
	if cmd == nil {
		return nil
	}
	return []tea.Cmd{func() tea.Msg {
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				if c == nil {
					continue
				}
				done := make(chan tea.Msg, 1)
				go func(c tea.Cmd) { done <- c() }(c)
				if m, ok := (<-done).(azDeletedMsg); ok {
					return m
				}
			}
		}
		return msg
	}}
}

func TestPager(t *testing.T) {
	p := pager{}
	lines := []string{"a", "b", "c", "d", "e"}
	out := p.render(lines, 2)
	if !strings.HasPrefix(out, "a\nb") || !strings.Contains(out, "3 more") {
		t.Fatalf("%q", out)
	}
	p.key("G")
	if out = p.render(lines, 2); !strings.HasPrefix(out, "d\ne") {
		t.Fatalf("end: %q", out)
	}
}

// TestPopLastScreen is the regression for a crash: closing the only screen
// emptied the stack, and the final redraw indexed it.
func TestPopLastScreen(t *testing.T) {
	d := testDeps(t, t.TempDir())
	a := newApp(d, newAbout(d))
	_, cmd := a.Update(popMsg{})
	if cmd == nil || len(a.stack) != 1 {
		t.Fatalf("pop of the last screen should quit and keep it; stack=%d", len(a.stack))
	}
	_ = a.render() // must not panic
}

func TestReviewNeedsY(t *testing.T) {
	d := testDeps(t, t.TempDir())
	d.DryRun = false
	m := newClean(d)
	m.started = true
	m.Update(scanDoneMsg{fakeResults()})
	m.Update(key("enter"))
	if m.phase != phReview {
		t.Fatal("enter should open review")
	}
	m.keysAfter = time.Time{}
	m.Update(key("enter"))
	if m.phase != phReview || !strings.Contains(plain(m.View(100, 25)), "Press y") {
		t.Fatal("enter must not start a real deletion")
	}
}

func TestDoneIgnoresStrayEnter(t *testing.T) {
	d := testDeps(t, t.TempDir())
	m := newClean(d)
	m.started = true
	m.results = fakeResults()
	m.order = m.results[:1]
	m.Update(elevDoneMsg{})
	if _, cmd := m.Update(key("enter")); cmd != nil || m.phase != phDone {
		t.Fatal("an Enter arriving with the summary must not close it")
	}
	m.keysAfter = time.Time{}
	if _, cmd := m.Update(key("enter")); cmd == nil {
		t.Fatal("enter should close the summary afterwards")
	}
}

// TestStaleResultsDropped: a scan that finishes after its screen was
// closed must not land in a newer screen of the same kind.
func TestStaleResultsDropped(t *testing.T) {
	d := testDeps(t, t.TempDir())
	a := newApp(d, newMenu(d))
	old := newClean(d)
	old.started = true
	a.Update(pushMsg{old})
	a.Update(popMsg{})
	fresh := newClean(d)
	fresh.started = true
	a.Update(pushMsg{fresh})
	a.Update(ownedMsg{owner: old, msg: scanDoneMsg{fakeResults()}})
	if fresh.phase != phScan || fresh.results != nil {
		t.Fatal("old screen's scan result reached the new screen")
	}
	a.Update(ownedMsg{owner: fresh, msg: scanDoneMsg{fakeResults()}})
	if fresh.phase != phSelect {
		t.Fatal("own result not delivered")
	}
	// A duplicate result arriving later must not reset the flow.
	fresh.phase = phReview
	a.Update(ownedMsg{owner: fresh, msg: scanDoneMsg{fakeResults()}})
	if fresh.phase != phReview {
		t.Fatal("late scan result reset the phase")
	}
}

func TestWrapTagsMessages(t *testing.T) {
	d := testDeps(t, t.TempDir())
	s := newAbout(d)
	msg := wrap(s, func() tea.Msg { return tickMsg{} })()
	if o, ok := msg.(ownedMsg); !ok || o.owner != s {
		t.Fatalf("not tagged: %T", msg)
	}
	if _, ok := wrap(s, tea.Quit)().(tea.QuitMsg); !ok {
		t.Fatal("bubbletea's own messages must pass through")
	}
	b := wrap(s, tea.Batch(tick(), pop))().(tea.BatchMsg)
	if _, ok := b[1]().(popMsg); !ok {
		t.Fatal("pop inside a batch must pass through")
	}
}

func TestCtrlCWaitsForRunningClean(t *testing.T) {
	d := testDeps(t, t.TempDir())
	m := newClean(d)
	m.started = true
	m.phase = phRun
	a := newApp(d, m)
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	if _, cmd := a.Update(ctrlC); cmd != nil || !a.stopping || m.ctx.Err() == nil {
		t.Fatal("first ctrl+c should cancel the run and wait")
	}
	_, cmd := a.Update(ownedMsg{owner: m, msg: userDoneMsg{}})
	if cmd == nil {
		t.Fatal("should quit once the run stopped")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected quit")
	}
}

func TestExtremeConfirmation(t *testing.T) {
	d := testDeps(t, t.TempDir())
	d.DryRun = false
	m := newClean(d)
	m.started = true
	var cmds []string
	var mu sync.Mutex
	m.eng.Exec = func(_ context.Context, argv ...string) (string, error) { // never the real docker
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, strings.Join(argv, " "))
		return "", nil
	}
	m.eng.ExecUser = m.eng.Exec
	tg := catalog.ByID("containers.docker-stopped")
	r := &cleaner.Result{Target: tg, ID: tg.ID, Name: tg.Name, Category: string(tg.Category), Risk: tg.Risk, Bytes: 3 << 20, Selected: true,
		Items: []catalog.Item{{ID: "abc", Label: "web  (nginx:latest)  Exited (0) 3 days ago"}}}
	m.Update(scanDoneMsg{[]*cleaner.Result{r}})
	if !strings.Contains(plain(m.View(100, 25)), "extreme") {
		t.Fatal("select view should tag extreme items")
	}
	m.Update(key("enter"))
	m.keysAfter = time.Time{}
	m.Update(key("y"))
	if m.phase != phExtreme {
		t.Fatalf("y on review should open the extreme confirmation, phase=%d", m.phase)
	}
	out := plain(m.View(100, 25))
	for _, want := range []string{"Extreme cleanup", "stopped containers", "web  (nginx:latest)", "cannot be brought back"} {
		if !strings.Contains(out, want) {
			t.Fatalf("extreme view missing %q:\n%s", want, out)
		}
	}
	// The y that confirmed Review must not also confirm this page.
	m.Update(key("y"))
	if m.phase != phExtreme {
		t.Fatal("keys right after the page opens must be ignored")
	}
	m.keysAfter = time.Time{}
	m.Update(key("enter"))
	if m.phase != phExtreme || !strings.Contains(plain(m.View(100, 25)), "Press y") {
		t.Fatal("enter must not confirm a real extreme cleanup")
	}
	m.Update(key("b"))
	if m.phase != phReview || m.eng.ExtremeConfirmed {
		t.Fatal("b should go back to review without confirming")
	}
	m.keysAfter = time.Time{}
	m.Update(key("y"))
	m.keysAfter = time.Time{}
	m.Update(key("y"))
	if m.phase != phRun || !m.eng.ExtremeConfirmed {
		t.Fatalf("y should confirm and start, phase=%d", m.phase)
	}
	m.cancel()
}
