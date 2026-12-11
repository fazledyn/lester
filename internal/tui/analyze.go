package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/fazledyn/lester/internal/analyzer"
	"github.com/fazledyn/lester/internal/fsutil"
)

type (
	azProgMsg struct{ p analyzer.Progress }
	azDoneMsg struct {
		res *analyzer.Result
		err error
	}
	// azSubMsg is a rescan of one directory (unfold or refresh).
	azSubMsg struct {
		node  *analyzer.Node
		fresh *analyzer.Result
		err   error
	}
	azDeletedMsg struct {
		nodes   []*analyzer.Node
		results []fsutil.Result
	}
)

type azMode int

const (
	azList azMode = iota
	azTop
)

type confirmDel struct {
	nodes     []*analyzer.Node
	bytes     int64
	protected []string
}

type analyze struct {
	d      *Deps
	g      glyphs
	path   string
	ctx    context.Context
	cancel context.CancelFunc

	started  bool
	scanning bool
	busy     string // background work in browse mode (unfold, rescan, delete)
	frame    int
	prog     analyzer.Progress
	err      error

	res       *analyzer.Result
	cur       *analyzer.Node
	sc        scroller
	positions map[*analyzer.Node]int // cursor to restore when going back up
	marks     map[*analyzer.Node]bool
	sortBy    analyzer.SortBy
	mode      azMode
	filter    string
	filtering bool
	confirm   *confirmDel
	help      bool
	toast     string
	disk      string
}

func newAnalyze(d *Deps, path string) *analyze {
	ctx, cancel := context.WithCancel(context.Background())
	return &analyze{d: d, g: pickGlyphs(d.ASCII), path: path, ctx: ctx, cancel: cancel,
		positions: map[*analyzer.Node]int{}, marks: map[*analyzer.Node]bool{}}
}

func (m *analyze) Title() string { return "Analyze" }

// Busy: a deletion is running.
func (m *analyze) Busy() bool { return m.busy == "Deleting" }

// Stop cancels it between files.
func (m *analyze) Stop() { m.cancel() }

func (m *analyze) Init() tea.Cmd {
	if m.started {
		return nil
	}
	m.started, m.scanning = true, true
	if total, free, err := analyzer.DiskUsage(m.path); err == nil {
		m.disk = fmt.Sprintf("disk: %s used of %s (%s free)", size(total-free), size(total), size(free))
	}
	ch := make(chan tea.Msg, 16)
	go func() {
		res, err := analyzer.Scan(m.ctx, m.path, m.scanOpts(func(p analyzer.Progress) {
			select {
			case ch <- azProgMsg{p}:
			default: // the UI is busy; skip this update
			}
		}))
		ch <- azDoneMsg{res, err}
		close(ch)
	}()
	return tea.Batch(drain(ch), tick())
}

func (m *analyze) scanOpts(progress func(analyzer.Progress)) analyzer.Options {
	return analyzer.Options{Fold: m.d.FoldDirs, TopFiles: m.d.TopFiles, Progress: progress}
}

func (m *analyze) Keys() [][2]string {
	switch {
	case m.scanning:
		return [][2]string{{"esc", "cancel"}}
	case m.confirm != nil:
		return [][2]string{{"y", "delete"}, {"n/esc", "cancel"}}
	case m.filtering:
		return [][2]string{{"type", "filter"}, {"enter", "done"}, {"esc", "clear"}}
	case m.help:
		return [][2]string{{"any key", "close help"}}
	}
	return [][2]string{{"↑/↓", "move"}, {"enter", "open"}, {"←", "up"}, {"space", "mark"}, {"d", "delete"},
		{"t", "large files"}, {"s", "sort"}, {"/", "filter"}, {"o", "reveal"}, {"r", "rescan"}, {"?", "help"}, {"q", "back"}}
}

// visible returns the rows for the current view.
func (m *analyze) visible() []*analyzer.Node {
	if m.cur == nil {
		return nil
	}
	if m.mode == azTop {
		var out []*analyzer.Node
		for _, f := range m.res.TopFiles {
			if n := f.Node(); n != nil && n.Attached(m.res.Root) {
				out = append(out, n)
			}
		}
		return out
	}
	if m.filter == "" {
		return m.cur.Children
	}
	q := strings.ToLower(m.filter)
	var out []*analyzer.Node
	for _, c := range m.cur.Children {
		if strings.Contains(strings.ToLower(c.Name), q) {
			out = append(out, c)
		}
	}
	return out
}

func (m *analyze) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.frame++
		if m.scanning || m.busy != "" {
			return m, tick()
		}
	case azProgMsg:
		m.prog = msg.p
	case azDoneMsg:
		m.scanning = false
		if msg.res == nil {
			m.err = msg.err
			return m, nil
		}
		m.res, m.cur = msg.res, msg.res.Root
		if msg.err != nil {
			m.toast = "Scan interrupted: totals are partial."
		}
	case azSubMsg:
		m.busy = ""
		if msg.err != nil || msg.fresh == nil {
			m.toast = fmt.Sprintf("Could not scan %s: %v", msg.node.Name, msg.err)
			return m, nil
		}
		msg.node.Adopt(msg.fresh.Root)
		msg.node.Sort(m.sortBy)
		m.res.Refresh(msg.fresh, m.topKeep())
		m.pruneMarks()
		if msg.node != m.cur {
			m.enter(msg.node)
		}
	case azDeletedMsg:
		m.busy = ""
		m.applyDeleted(msg)
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *analyze) key(msg tea.KeyPressMsg) (screen, tea.Cmd) {
	k := msg.String()
	switch {
	case m.scanning:
		if k == "esc" || k == "q" {
			m.cancel()
			return m, pop
		}
		return m, nil
	case m.err != nil:
		return m, pop
	case m.busy != "":
		return m, nil
	case m.help:
		m.help = false
		return m, nil
	case m.confirm != nil:
		switch k {
		case "y", "Y":
			return m, m.deleteConfirmed()
		case "n", "N", "esc", "q":
			m.confirm = nil
		}
		return m, nil
	case m.filtering:
		switch k {
		case "enter":
			m.filtering = false
		case "esc":
			m.filtering, m.filter = false, ""
		case "backspace":
			if r := []rune(m.filter); len(r) > 0 {
				m.filter = string(r[:len(r)-1])
			}
		default:
			if t := msg.Text; t != "" {
				m.filter += t
			}
		}
		m.sc.cursor = 0
		return m, nil
	}

	rows := m.visible()
	m.toast = ""
	if m.sc.move(k, len(rows), 10) {
		return m, nil
	}
	var sel *analyzer.Node
	if m.sc.cursor < len(rows) {
		sel = rows[m.sc.cursor]
	}
	switch k {
	case "q":
		return m, pop
	case "esc":
		switch {
		case m.filter != "":
			m.filter = ""
		case m.mode == azTop:
			m.mode = azList
		case len(m.marks) > 0:
			m.marks = map[*analyzer.Node]bool{}
		default:
			return m, pop
		}
	case "enter", "right", "l":
		if m.mode == azTop && sel != nil {
			m.mode = azList
			m.enter(sel.Parent())
			m.selectNode(sel)
			return m, nil
		}
		if sel != nil && sel.IsDir && !sel.Link && !sel.OtherFS {
			if sel.Folded {
				return m, m.rescan(sel, "Opening "+sel.Name)
			}
			m.enter(sel)
		}
	case "left", "h", "backspace":
		if m.mode == azTop {
			m.mode = azList
		} else if p := m.cur.Parent(); p != nil {
			child := m.cur
			m.filter = ""
			m.cur = p
			m.cur.Sort(m.sortBy) // the sort may have changed while below
			m.sc.cursor = m.positions[p]
			m.selectNode(child)
		}
	case "space", "x":
		if sel != nil && sel != m.res.Root {
			if m.marks[sel] {
				delete(m.marks, sel)
			} else {
				m.marks[sel] = true
			}
			m.sc.move("down", len(rows), 1)
		}
	case "d", "delete":
		m.askDelete(sel)
	case "t":
		if m.mode == azTop {
			m.mode = azList
		} else {
			m.mode, m.sc = azTop, scroller{}
		}
	case "s":
		m.sortBy = (m.sortBy + 1) % 3
		m.cur.Sort(m.sortBy)
	case "/":
		if m.mode == azList {
			m.filtering = true
		}
	case "o":
		target := m.cur
		if sel != nil {
			target = sel
		}
		if err := m.d.Info.Reveal(target.Path(), target.IsDir); err != nil {
			m.toast = "Could not open: " + err.Error()
		}
	case "r":
		return m, m.rescan(m.cur, "Rescanning "+m.cur.Name)
	case "?":
		m.help = true
	}
	return m, nil
}

// topKeep is how many largest files the list holds.
func (m *analyze) topKeep() int {
	if m.d.TopFiles > 0 {
		return m.d.TopFiles
	}
	return 50
}

// pruneMarks forgets marks on nodes that left the tree (deleted, or
// replaced by a rescan).
func (m *analyze) pruneMarks() {
	for n := range m.marks {
		if !n.Attached(m.res.Root) {
			delete(m.marks, n)
		}
	}
}

func (m *analyze) enter(n *analyzer.Node) {
	m.positions[m.cur] = m.sc.cursor
	m.cur, m.filter = n, ""
	m.cur.Sort(m.sortBy)
	m.sc = scroller{}
}

func (m *analyze) selectNode(n *analyzer.Node) {
	for i, c := range m.visible() {
		if c == n {
			m.sc.cursor = i
		}
	}
}

func (m *analyze) rescan(n *analyzer.Node, label string) tea.Cmd {
	m.busy = label
	fold := m.d.FoldDirs
	path := n.Path()
	opts := m.scanOpts(nil)
	if n.Folded {
		opts.Fold = []string{} // the user asked to look inside
	} else {
		opts.Fold = fold
	}
	return tea.Batch(tick(), func() tea.Msg {
		res, err := analyzer.Scan(m.ctx, path, opts)
		return azSubMsg{node: n, fresh: res, err: err}
	})
}

func (m *analyze) askDelete(sel *analyzer.Node) {
	var nodes []*analyzer.Node
	if len(m.marks) > 0 {
		for n := range m.marks {
			if n.Attached(m.res.Root) {
				nodes = append(nodes, n)
			}
		}
	} else if sel != nil {
		nodes = []*analyzer.Node{sel}
	}
	if len(nodes) == 0 {
		m.toast = "Nothing to delete: move to an item or mark some with space."
		return
	}
	c := &confirmDel{}
	for _, n := range nodes {
		if why := analyzer.Protected(m.d.Guard, m.res.Root, n); why != "" {
			c.protected = append(c.protected, n.Name+": "+shortReason(why))
			continue
		}
		c.nodes = append(c.nodes, n)
		c.bytes += n.Size
	}
	m.confirm = c
}

func shortReason(err string) string {
	if i := strings.LastIndex(err, ": "); i >= 0 {
		return err[i+2:]
	}
	return err
}

func (m *analyze) deleteConfirmed() tea.Cmd {
	c := m.confirm
	m.confirm = nil
	if len(c.nodes) == 0 {
		return nil
	}
	m.busy = "Deleting"
	root, paths, dry := m.res.Root.Path(), analyzer.Paths(c.nodes), m.d.DryRun
	nodes := c.nodes
	return tea.Batch(tick(), func() tea.Msg {
		res := analyzer.RemoveFromDisk(m.ctx, m.d.Guard, root, paths, dry, m.d.Log)
		return azDeletedMsg{nodes: nodes, results: res}
	})
}

func (m *analyze) applyDeleted(msg azDeletedMsg) {
	var freed int64
	var failed []string
	for i, r := range msg.results {
		freed += r.Freed
		if r.Status != "REMOVED" && r.Status != "DRYRUN" || r.Skipped > 0 {
			reason := ""
			if len(r.Errors) > 0 {
				reason = ": " + shortReason(r.Errors[0])
			}
			failed = append(failed, msg.nodes[i].Name+reason)
		}
	}
	if !m.d.DryRun {
		analyzer.Detach(msg.nodes, msg.results)
	}
	m.pruneMarks()
	m.res.Refresh(nil, m.topKeep())
	if m.d.DryRun {
		m.toast = fmt.Sprintf("Dry run: would free %s from %d item(s).", size(freed), len(msg.nodes))
	} else {
		m.toast = fmt.Sprintf("Deleted %d item(s), freed %s.", len(msg.nodes)-len(failed), size(freed))
	}
	if len(failed) > 0 {
		m.toast += fmt.Sprintf(" %d not (fully) deleted: %s", len(failed), strings.Join(failed, "; "))
	}
	m.sc.clamp(len(m.visible()))
}

// ---- views

func (m *analyze) View(w, h int) string {
	switch {
	case m.err != nil:
		return "\n  " + sErr.Render("Cannot analyze "+m.path+": "+m.err.Error()) + "\n\n  " + sDim.Render("Press any key to go back.")
	case m.scanning:
		spin := sTitle.Render(m.g.Spinner[m.frame%len(m.g.Spinner)])
		cur := strings.TrimPrefix(m.prog.Current, m.path)
		return fmt.Sprintf("\n  %s Scanning %s\n\n  %s files · %s\n  %s", spin, sBold.Render(m.path),
			commas(m.prog.Files), size(m.prog.Bytes), sDim.Render(cut(cur, w-4)))
	case m.help:
		return m.viewHelp()
	}

	var b strings.Builder
	title := m.cur.Path()
	if m.mode == azTop {
		title = "Largest files under " + m.res.Root.Path()
	}
	b.WriteString(cut(" "+sBold.Render(title)+"  "+sDim.Render(size(m.cur.Size)+" · "+commas(m.cur.Files)+" files"), w) + "\n")
	info := m.disk
	if len(m.marks) > 0 {
		var mb int64
		for n := range m.marks {
			mb += n.Size
		}
		info = sMark.Render(fmt.Sprintf("%d marked (%s)", len(m.marks), size(mb))) + "  " + info
	}
	if m.d.Info.IsWindowsDrive(m.cur.Path()) {
		info = sWarn.Render("Windows drive (read-only from WSL)") + "  " + info
	}
	if m.filter != "" || m.filtering {
		info = sWarn.Render("filter: "+m.filter) + "  " + info
	}
	info += sDim.Render("  sort: " + [...]string{"size", "name", "modified"}[m.sortBy])
	b.WriteString(cut(" "+info, w) + "\n")

	rows := m.visible()
	listH := h - 3
	if m.confirm != nil {
		listH = max(h-3-m.confirmHeight(), 3)
	}
	from, to := m.sc.window(len(rows), listH)
	total := m.cur.Size
	if m.mode == azTop {
		total = m.res.Root.Size
	}
	for i := from; i < to; i++ {
		b.WriteString(m.row(rows[i], i == m.sc.cursor, total, w) + "\n")
	}
	if len(rows) == 0 {
		b.WriteString(sDim.Render("  (empty)") + "\n")
	}
	for i := to - from; i < listH; i++ {
		b.WriteString("\n")
	}
	switch {
	case m.confirm != nil:
		b.WriteString(m.viewConfirm(w))
	case m.busy != "":
		b.WriteString(" " + sTitle.Render(m.g.Spinner[m.frame%len(m.g.Spinner)]) + " " + m.busy + "…")
	case m.toast != "":
		b.WriteString(cut(" "+sWarn.Render(m.toast), w))
	}
	return b.String()
}

func (m *analyze) row(n *analyzer.Node, cursor bool, total int64, w int) string {
	mark := "  "
	if m.marks[n] {
		mark = sMark.Render("* ")
	}
	name := n.Name
	if m.mode == azTop {
		name = strings.TrimPrefix(strings.TrimPrefix(n.Path(), m.res.Root.Path()), string(os.PathSeparator))
	}
	var tags []string
	switch {
	case n.Link:
		name += " ->"
		tags = append(tags, "link")
	case n.OtherFS:
		name += "/"
		tags = append(tags, "other drive")
	case n.IsDir:
		name += "/"
	}
	if n.Folded {
		tags = append(tags, "folded")
	}
	if n.Errors > 0 && n.IsDir {
		tags = append(tags, commas(n.Errors)+" unreadable")
	}
	tag := ""
	if len(tags) > 0 {
		tag = "  " + sDim.Render("("+strings.Join(tags, ", ")+")")
	}
	barW := 20
	if w < 90 {
		barW = 10
	}
	left := fmt.Sprintf("%s%10s %s  %s  ", mark, size(n.Size), pct(n.Size, total), bar(n.Size, total, barW, m.g))
	line := cut(left+name+tag, w)
	if cursor {
		return sCursor.Render(padRight(ansi.Strip(line), w))
	}
	return line
}

func (m *analyze) confirmHeight() int {
	return min(len(m.confirm.nodes), 6) + len(m.confirm.protected) + 5
}

func (m *analyze) viewConfirm(w int) string {
	c := m.confirm
	var lines []string
	if len(c.nodes) > 0 {
		verb := "Permanently delete"
		if m.d.DryRun {
			verb = "Dry run: pretend to delete"
		}
		lines = append(lines, sBold.Render(fmt.Sprintf("%s %d item(s), %s?", verb, len(c.nodes), size(c.bytes))))
		for i, n := range c.nodes {
			if i == 6 {
				lines = append(lines, sDim.Render(fmt.Sprintf("… and %d more", len(c.nodes)-6)))
				break
			}
			lines = append(lines, fmt.Sprintf("%10s  %s", size(n.Size), n.Path()))
		}
	} else {
		lines = append(lines, sBold.Render("Nothing here can be deleted."))
	}
	for _, p := range c.protected {
		lines = append(lines, sErr.Render(m.g.Shield+": "+p))
	}
	if len(c.nodes) > 0 {
		lines = append(lines, sWarn.Render("This cannot be undone. y = delete, n = cancel"))
	} else {
		lines = append(lines, sDim.Render("press esc"))
	}
	for i := range lines {
		lines[i] = cut(lines[i], w-6)
	}
	return sDialog.Render(strings.Join(lines, "\n"))
}

func (m *analyze) viewHelp() string {
	keys := [][2]string{
		{"↑/↓ k/j", "move"}, {"g/G pgup/pgdn", "top / bottom / page"},
		{"enter → l", "open folder (also unfolds node_modules, .git, …)"},
		{"← h backspace", "go up"}, {"space", "mark / unmark (several allowed)"},
		{"d delete", "delete marked items, or the one under the cursor"},
		{"t", "toggle the largest-files view"}, {"s", "sort by size, name, modified"},
		{"/", "filter by name"}, {"o", "reveal in Finder / Explorer / file manager"},
		{"r", "rescan this folder"}, {"esc", "clear filter / marks, or go back"}, {"q", "back"},
		{"ctrl+c", "quit Lester"},
	}
	var b strings.Builder
	b.WriteString("\n " + sBold.Render("Keys") + "\n\n")
	for _, k := range keys {
		b.WriteString(fmt.Sprintf("   %s %s\n", sHelpKey.Render(fmt.Sprintf("%-16s", k[0])), k[1]))
	}
	b.WriteString("\n " + sDim.Render("Deletion is permanent and goes through Lester's safety checks: protected"+
		"\n folders, credentials and whitelisted paths are refused."))
	return b.String()
}

func commas(n int64) string {
	if n < 0 {
		return "-" + commas(-n)
	}
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
