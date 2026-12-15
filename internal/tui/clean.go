package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/oplog"
)

type cleanPhase int

const (
	phScan cleanPhase = iota
	phSelect
	phReview
	phExtreme // second confirmation, listing what Extreme items remove
	phRun
	phDone
)

type cleanRow struct {
	cat catalog.Category
	r   *cleaner.Result // nil: category header
}

type (
	scanProgMsg struct{ ev cleaner.Event }
	scanDoneMsg struct{ results []*cleaner.Result }
	runProgMsg  struct{ ev cleaner.Event }
	userDoneMsg struct{ outs []cleaner.Outcome }
	elevDoneMsg struct {
		outs []elevate.Outcome
		err  error
	}
)

type clean struct {
	d      *Deps
	g      glyphs
	eng    *cleaner.Engine
	ctx    context.Context
	cancel context.CancelFunc

	started bool
	phase   cleanPhase
	frame   int
	// keysAfter ignores keys briefly after a phase change, so a key meant
	// for the previous step (a double Enter, or the Enter that ended a sudo
	// password and reached Lester too) cannot act on the new one.
	keysAfter time.Time

	// scan
	total, scanned int
	lastName       string
	results        []*cleaner.Result
	collapsed      map[catalog.Category]bool
	rows           []cleanRow
	sc             scroller
	details        bool
	note           string

	// review / run / done
	pg       pager
	order    []*cleaner.Result
	admin    []*cleaner.Result
	outcomes map[string]cleaner.Outcome
	ran      int
	runName  string
	freed    int64
}

func newClean(d *Deps) *clean {
	ctx, cancel := context.WithCancel(context.Background())
	eng := d.NewEngine()
	eng.Aggressive = d.Aggressive
	eng.Extreme = d.Extreme
	eng.Elevate = nil // the TUI runs the elevated helper itself, around the terminal
	return &clean{d: d, g: pickGlyphs(d.ASCII), eng: eng, ctx: ctx, cancel: cancel,
		collapsed: map[catalog.Category]bool{}, outcomes: map[string]cleaner.Outcome{}}
}

func (m *clean) Title() string { return "Clean" }

func (m *clean) Init() tea.Cmd {
	if m.started {
		return nil
	}
	m.started = true
	m.total = len(m.d.Targets)
	ch := make(chan tea.Msg, 256)
	go func() {
		res := m.eng.Scan(m.ctx, m.d.Targets, func(ev cleaner.Event) { ch <- scanProgMsg{ev} })
		cleaner.ApplySelection(res, m.d.Only, m.d.NoElevate, m.d.Info.IsElevated)
		ch <- scanDoneMsg{res}
		close(ch)
	}()
	return tea.Batch(drain(ch), tick())
}

func (m *clean) Keys() [][2]string {
	switch m.phase {
	case phScan:
		return [][2]string{{"esc", "cancel"}}
	case phSelect:
		return [][2]string{{"↑/↓", "move"}, {"space", "toggle"}, {"←/→", "fold"}, {"a/A", "safe/+moderate"}, {"n", "none"}, {"i", "details"}, {"enter", "review"}, {"esc", "back"}}
	case phReview:
		if m.d.DryRun {
			return [][2]string{{"y/enter", "dry run"}, {"↑/↓", "scroll"}, {"b/esc", "back"}}
		}
		return [][2]string{{"y", "delete now"}, {"↑/↓", "scroll"}, {"b/esc", "back"}}
	case phExtreme:
		if m.d.DryRun {
			return [][2]string{{"y/enter", "dry run"}, {"↑/↓", "scroll"}, {"b/esc", "back"}}
		}
		return [][2]string{{"y", "remove all of this"}, {"↑/↓", "scroll"}, {"b/esc", "back"}}
	case phRun:
		return [][2]string{{"", "cleaning… please wait"}}
	}
	return [][2]string{{"↑/↓", "scroll"}, {"enter/esc", "done"}}
}

func (m *clean) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.frame++
		if m.phase == phScan || m.phase == phRun {
			return m, tick()
		}
		return m, nil
	case scanProgMsg:
		m.scanned++
		m.lastName = msg.ev.Name
		return m, nil
	case scanDoneMsg:
		if m.phase != phScan {
			return m, nil
		}
		m.results = msg.results
		m.phase = phSelect
		m.rebuild()
		return m, nil
	case runProgMsg:
		m.ran++
		m.runName = msg.ev.Name
		if msg.ev.Bytes > 0 {
			m.freed += msg.ev.Bytes
		}
		return m, nil
	case userDoneMsg:
		for _, o := range msg.outs {
			m.outcomes[o.ID] = o
		}
		if len(m.admin) > 0 {
			return m, m.startElevation()
		}
		m.finish()
		return m, nil
	case elevDoneMsg:
		for _, r := range m.admin {
			m.outcomes[r.ID] = cleaner.Outcome{ID: r.ID, Name: r.Name, Status: string(oplog.Skipped), Errors: []string{"elevated helper did not report"}}
			if msg.err != nil {
				m.outcomes[r.ID] = cleaner.Outcome{ID: r.ID, Name: r.Name, Status: string(oplog.Skipped), Errors: []string{msg.err.Error()}}
			}
		}
		for _, o := range msg.outs {
			m.outcomes[o.ID] = cleaner.Outcome(o)
		}
		m.finish()
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

// settle starts the key grace period after a phase change.
func (m *clean) settle() { m.keysAfter = time.Now().Add(400 * time.Millisecond) }

func (m *clean) key(k string) (screen, tea.Cmd) {
	if time.Now().Before(m.keysAfter) {
		return m, nil
	}
	switch m.phase {
	case phScan:
		if k == "esc" || k == "q" {
			m.cancel()
			return m, pop
		}
	case phSelect:
		return m.selectKey(k)
	case phReview:
		if m.pg.key(k) {
			return m, nil
		}
		switch k {
		case "y", "Y":
			return m, m.confirmed()
		case "enter":
			if m.d.DryRun { // nothing is deleted: enter is fine
				return m, m.confirmed()
			}
			m.note = "Press y to delete permanently, or b to go back."
		case "b", "esc", "n", "q", "left", "h":
			m.phase = phSelect
		}
	case phExtreme:
		if m.pg.key(k) {
			return m, nil
		}
		switch k {
		case "y", "Y":
			m.eng.ExtremeConfirmed = true
			return m, m.startRun()
		case "enter":
			if m.d.DryRun {
				return m, m.startRun()
			}
			m.note = "Press y to remove everything listed, or b to go back."
		case "b", "esc", "n", "q", "left", "h":
			m.phase, m.note, m.pg = phReview, "", pager{}
			m.settle()
		}
	case phDone:
		if m.pg.key(k) {
			return m, nil
		}
		switch k {
		case "enter", "esc", "q":
			return m, pop
		}
	}
	return m, nil
}

func (m *clean) selectKey(k string) (screen, tea.Cmd) {
	if m.sc.move(k, len(m.rows), 10) {
		return m, nil
	}
	if len(m.rows) == 0 {
		if k == "esc" || k == "q" || k == "enter" {
			return m, pop
		}
		return m, nil
	}
	row := m.rows[m.sc.cursor]
	m.note = ""
	switch k {
	case "esc", "q":
		return m, pop
	case "space", "x":
		if row.r == nil {
			m.toggleCategory(row.cat)
		} else if cleaner.Selectable(row.r, m.d.NoElevate) {
			row.r.Selected = !row.r.Selected
		} else {
			m.note = "This item cannot be selected: " + reason(row.r)
		}
	case "right", "l":
		if row.r == nil {
			m.collapsed[row.cat] = false
			m.rebuild()
		}
	case "left", "h":
		m.collapsed[row.cat] = true
		m.rebuild()
		for i, rw := range m.rows {
			if rw.r == nil && rw.cat == row.cat {
				m.sc.cursor = i
			}
		}
	case "a", "A":
		for _, r := range m.results {
			if cleaner.Selectable(r, m.d.NoElevate) && (r.Risk == catalog.Safe || (k == "A" && r.Risk == catalog.Moderate)) && (!r.Root || m.d.Info.IsElevated) {
				r.Selected = true
			}
		}
	case "n":
		for _, r := range m.results {
			r.Selected = false
		}
	case "i":
		m.details = !m.details
	case "enter":
		m.order = m.selected()
		if len(m.order) == 0 {
			m.note = "Nothing selected: press space to tick items."
			return m, nil
		}
		m.pg = pager{}
		m.phase = phReview
		m.note = ""
		m.settle()
	}
	return m, nil
}

func reason(r *cleaner.Result) string {
	switch {
	case r.Hint:
		return "it is shown for information only."
	case r.Err != "":
		return r.Err
	}
	return "administrator items are disabled (--no-elevate)."
}

func (m *clean) toggleCategory(c catalog.Category) {
	all := true
	for _, r := range m.results {
		if catalog.Category(r.Category) == c && cleaner.Selectable(r, m.d.NoElevate) && !r.Selected {
			all = false
		}
	}
	for _, r := range m.results {
		if catalog.Category(r.Category) == c && cleaner.Selectable(r, m.d.NoElevate) {
			r.Selected = !all
		}
	}
}

func (m *clean) rebuild() {
	m.rows = m.rows[:0]
	for _, c := range catalog.Categories {
		var items []*cleaner.Result
		for _, r := range m.results {
			if catalog.Category(r.Category) == c.ID {
				items = append(items, r)
			}
		}
		if len(items) == 0 {
			continue
		}
		m.rows = append(m.rows, cleanRow{cat: c.ID})
		if !m.collapsed[c.ID] {
			for _, r := range items {
				m.rows = append(m.rows, cleanRow{cat: c.ID, r: r})
			}
		}
	}
	m.sc.clamp(len(m.rows))
}

func (m *clean) selected() []*cleaner.Result {
	var s []*cleaner.Result
	for _, r := range m.results {
		if r.Selected {
			s = append(s, r)
		}
	}
	return s
}

// upTo returns "up to " when a total includes upper-bound estimates.
func upTo(rs []*cleaner.Result) string {
	for _, r := range rs {
		if r.UpTo && r.Bytes > 0 {
			return "up to "
		}
	}
	return ""
}

func totals(rs []*cleaner.Result) (bytes int64, admin int) {
	for _, r := range rs {
		if r.Bytes > 0 {
			bytes += r.Bytes
		}
		if r.Root {
			admin++
		}
	}
	return
}

// startRun cleans the non-admin items in the background; admin items
// follow in the elevated helper (see startElevation).
// confirmed moves on from Review: to the Extreme confirmation when such
// items are selected, otherwise straight to cleaning.
func (m *clean) confirmed() tea.Cmd {
	if len(cleaner.Extreme(m.order)) > 0 {
		m.phase, m.note, m.pg = phExtreme, "", pager{}
		m.settle()
		return nil
	}
	return m.startRun()
}

func (m *clean) startRun() tea.Cmd {
	var user []*cleaner.Result
	m.admin = nil
	for _, r := range m.order {
		if r.Root && !m.d.Info.IsElevated && !m.d.DryRun {
			m.admin = append(m.admin, r)
		} else {
			user = append(user, r)
		}
	}
	m.phase, m.ran, m.freed = phRun, 0, 0
	ch := make(chan tea.Msg, 64)
	go func() {
		outs := m.eng.Clean(m.ctx, user, m.d.DryRun, func(ev cleaner.Event) { ch <- runProgMsg{ev} })
		ch <- userDoneMsg{outs}
		close(ch)
	}()
	return tea.Batch(drain(ch), tick())
}

func (m *clean) startElevation() tea.Cmd {
	ids := make([]string, len(m.admin))
	for i, r := range m.admin {
		ids[i] = r.ID
	}
	fail := func(err error) tea.Cmd {
		return func() tea.Msg { return elevDoneMsg{err: err} }
	}
	if !m.d.Info.CanElevate {
		return fail(fmt.Errorf("cannot get administrator rights here (no sudo)"))
	}
	runID := oplog.NewRunID()
	if m.d.Log != nil {
		runID = m.d.Log.RunID
	}
	files, err := elevate.WritePlan(m.d.Dirs.State, elevate.Plan{RunID: runID, IDs: ids, UserHome: m.d.Info.Home, Settings: m.d.Elev})
	if err != nil {
		return fail(fmt.Errorf("preparing elevation: %w", err))
	}
	m.runName = "waiting for administrator approval"
	if cmd := elevate.TerminalCmd(m.d.Exe, files, len(ids)); cmd != nil {
		// Hand the terminal to sudo, then come back.
		return tea.ExecProcess(cmd, func(err error) tea.Msg {
			outs, cerr := elevate.Collect(files, err, m.d.Log)
			files.Cleanup()
			return elevDoneMsg{outs: outs, err: cerr}
		})
	}
	return func() tea.Msg { // Windows: UAC is its own window
		outs, cerr := elevate.Collect(files, elevate.Launch(m.ctx, m.d.Exe, files, true), m.d.Log)
		files.Cleanup()
		return elevDoneMsg{outs: outs, err: cerr}
	}
}

// Busy: files are being deleted (ctrl+c then stops after the current one).
func (m *clean) Busy() bool { return m.phase == phRun }

// Stop cancels the run; the engine stops between files.
func (m *clean) Stop() { m.cancel() }

func (m *clean) finish() {
	m.phase = phDone
	m.settle()
	defer func() {
		for _, o := range m.outcomes {
			if o.Status == string(oplog.Failed) {
				m.d.failed = true
			}
		}
	}()
	m.freed = 0
	for _, r := range m.order {
		if o, ok := m.outcomes[r.ID]; ok && o.Freed > 0 {
			m.freed += o.Freed
		}
	}
	m.pg = pager{}
}

// ---- views

func (m *clean) View(w, h int) string {
	switch m.phase {
	case phScan:
		return m.viewScan(w)
	case phSelect:
		return m.viewSelect(w, h)
	case phReview:
		return m.viewReview(w, h)
	case phExtreme:
		return m.viewExtreme(w, h)
	case phRun:
		return m.viewRun(w)
	}
	return m.viewDone(w, h)
}

func (m *clean) spin() string { return sTitle.Render(m.g.Spinner[m.frame%len(m.g.Spinner)]) }

func (m *clean) viewScan(w int) string {
	return fmt.Sprintf("\n  %s Scanning %d/%d  %s", m.spin(), m.scanned, m.total, sDim.Render(cut(m.lastName, w-30)))
}

func (m *clean) viewSelect(w, h int) string {
	if len(m.rows) == 0 {
		return "\n  " + sOK.Render("Nothing to clean was found.") + "\n\n  " + sDim.Render("Press enter to go back.")
	}
	detailH := 0
	if m.details {
		detailH = 7
	}
	listH := h - 2 - detailH
	from, to := m.sc.window(len(m.rows), listH)
	sizeW := 10
	var b strings.Builder
	for i := from; i < to; i++ {
		row := m.rows[i]
		cursor := "  "
		if i == m.sc.cursor {
			cursor = sTitle.Render(m.g.Cursor) + " "
		}
		var left, right string
		if row.r == nil {
			arrow := m.g.Open
			if m.collapsed[row.cat] {
				arrow = m.g.Closed
			}
			bytes, n, sel := m.catStats(row.cat)
			left = fmt.Sprintf("%s %s %s %s", arrow, m.catBox(row.cat), sBold.Render(row.cat.Title()), sDim.Render(fmt.Sprintf("(%d/%d)", sel, n)))
			right = size(bytes)
		} else {
			r := row.r
			left = "    " + m.itemBox(r) + " " + r.Name + m.tags(r)
			right = size(r.Bytes)
			if r.UpTo && r.Bytes > 0 {
				right = m.g.AtMost + " " + right
			}
			if r.Err != "" {
				right = "-"
			}
		}
		pad := w - 1 - sizeW
		line := padRight(cut(cursor+left, pad), pad) + fmt.Sprintf("%*s", sizeW, right)
		if i == m.sc.cursor {
			line = sCursor.Render(padRight(cut(cursor+ansi.Strip(left), pad), pad) + fmt.Sprintf("%*s", sizeW, right))
		}
		b.WriteString(line + "\n")
	}
	for i := to - from; i < listH; i++ {
		b.WriteString("\n")
	}
	bytes, admin := totals(m.selected())
	status := fmt.Sprintf(" Selected: %s in %d item(s)", sBold.Render(upTo(m.selected())+size(bytes)), len(m.selected()))
	if admin > 0 {
		status += sWarn.Render(fmt.Sprintf("  (%d need admin)", admin))
	}
	if m.note != "" {
		status = " " + sWarn.Render(m.note)
	}
	b.WriteString(rule(w, m.g) + "\n" + cut(status, w))
	if m.details {
		b.WriteString("\n" + m.viewDetails(w))
	}
	return b.String()
}

func (m *clean) catStats(c catalog.Category) (bytes int64, n, sel int) {
	for _, r := range m.results {
		if catalog.Category(r.Category) != c {
			continue
		}
		n++
		if r.Selected {
			sel++
		}
		if r.Bytes > 0 && !r.Hint {
			bytes += r.Bytes
		}
	}
	return
}

func (m *clean) catBox(c catalog.Category) string {
	_, n, sel := m.catStats(c)
	switch {
	case sel == 0:
		return "[ ]"
	case sel == n:
		return sOK.Render("[x]")
	}
	return sWarn.Render("[~]")
}

func (m *clean) itemBox(r *cleaner.Result) string {
	switch {
	case r.Hint:
		return sDim.Render(" i ")
	case r.Err != "":
		return sDim.Render("[-]")
	case r.Selected:
		return sOK.Render("[x]")
	}
	return "[ ]"
}

func (m *clean) tags(r *cleaner.Result) string {
	var t []string
	if r.Risk == catalog.Moderate && !r.Hint {
		t = append(t, sWarn.Render("moderate"))
	}
	if r.Risk == catalog.Advanced && !r.Hint {
		t = append(t, sErr.Render("advanced"))
	}
	if r.Risk == catalog.Extreme && !r.Hint {
		t = append(t, sErr.Render("extreme"))
	}
	if r.Root {
		t = append(t, sMark.Render(m.g.Lock))
	}
	if len(r.Running) > 0 {
		t = append(t, sWarn.Render(m.g.Warn+" "+strings.Join(r.Running, ", ")+" running"))
	}
	if r.Partial {
		t = append(t, sDim.Render("partly unreadable"))
	}
	if r.Err != "" {
		t = append(t, sErr.Render(r.Err))
	}
	if len(t) == 0 {
		return ""
	}
	return "  " + strings.Join(t, " ")
}

func (m *clean) viewDetails(w int) string {
	row := m.rows[m.sc.cursor]
	if row.r == nil {
		return sDim.Render("  Select an item to see its details.")
	}
	r, t := row.r, row.r.Target
	method := "deletes the paths below"
	switch {
	case t.Hint:
		method = "information only"
	case t.Run != nil:
		method = "built-in cleaner"
	case r.UsesCmd:
		parts := make([]string, len(t.Cmd))
		for i, c := range t.Cmd {
			parts[i] = strings.Join(c, " ")
		}
		method = "runs: " + strings.Join(parts, " && ")
	}
	lines := []string{
		sBold.Render(r.Name) + sDim.Render("  "+r.ID+" · "+r.Risk.String()),
		sDim.Render(t.Help),
		"Method: " + method,
	}
	for i, c := range r.Candidates {
		if i == 3 {
			lines = append(lines, sDim.Render(fmt.Sprintf("  … and %d more paths", len(r.Candidates)-3)))
			break
		}
		lines = append(lines, sDim.Render(fmt.Sprintf("  %9s  %s", size(c.Size.OnDisk), c.Path)))
	}
	for i := range lines {
		lines[i] = cut("  "+lines[i], w)
	}
	return strings.Join(lines, "\n")
}

func (m *clean) viewReview(w, h int) string {
	bytes, admin := totals(m.order)
	var b strings.Builder
	if m.d.DryRun {
		b.WriteString(" " + sWarn.Render("Dry run: nothing will be deleted.") + "\n")
	} else {
		b.WriteString(" " + sErr.Render("These items will be deleted permanently. This cannot be undone.") + "\n")
	}
	about := upTo(m.order)
	if about == "" {
		about = "about "
	}
	b.WriteString(fmt.Sprintf(" %d item(s), %s\n", len(m.order), sBold.Render(about+size(bytes))))
	if admin > 0 && !m.d.DryRun && !m.d.Info.IsElevated {
		how := "sudo will ask for your password."
		if m.d.Info.OS == "windows" {
			how = "Windows will ask for permission."
		}
		b.WriteString(" " + sMark.Render(fmt.Sprintf("%d item(s) need administrator rights: %s", admin, how)) + "\n")
	}
	if m.note != "" {
		b.WriteString(" " + sWarn.Render(m.note) + "\n")
	} else {
		b.WriteString("\n")
	}
	var lines []string
	for _, r := range m.order {
		tag := ""
		if r.Root {
			tag = "  " + sMark.Render(m.g.Lock)
		}
		lines = append(lines, cut(fmt.Sprintf("   %10s  %s%s", size(r.Bytes), r.Name, tag), w))
	}
	b.WriteString(m.pg.render(lines, h-5))
	return b.String()
}

func (m *clean) viewExtreme(w, h int) string {
	var b strings.Builder
	b.WriteString(" " + sErr.Render("Extreme cleanup") + sDim.Render("  confirm separately") + "\n")
	if m.d.DryRun {
		b.WriteString(" " + sWarn.Render("Dry run: nothing will be removed.") + "\n")
	} else {
		b.WriteString(" " + sErr.Render("Everything below is removed for good. It is not a cache: it cannot be brought back.") + "\n")
	}
	if m.note != "" {
		b.WriteString(" " + sWarn.Render(m.note) + "\n")
	} else {
		b.WriteString("\n")
	}
	var lines []string
	for _, r := range cleaner.Extreme(m.order) {
		lines = append(lines, cut(fmt.Sprintf(" %s  %s", sBold.Render(r.Name), size(r.Bytes)), w))
		for _, l := range wrapText(r.Target.Help, w-4) {
			lines = append(lines, sDim.Render("   "+l))
		}
		for _, it := range r.Items {
			lines = append(lines, cut("   - "+it.Label, w))
		}
		lines = append(lines, "")
	}
	b.WriteString(m.pg.render(lines, h-4))
	return b.String()
}

func (m *clean) viewRun(w int) string {
	return fmt.Sprintf("\n  %s Cleaning %d/%d  %s\n\n  %s so far",
		m.spin(), min(m.ran+1, len(m.order)), len(m.order), sDim.Render(cut(m.runName, w-30)), size(m.freed))
}

func (m *clean) viewDone(w, h int) string {
	var b strings.Builder
	if m.d.DryRun {
		b.WriteString(" " + sWarn.Render("Dry run: nothing was deleted.") + "  Would free " + sBold.Render(upTo(m.order)+size(m.freed)) + "\n")
	} else {
		b.WriteString(" " + sOK.Render("Done.") + "  Freed " + sBold.Render(size(m.freed)) + "\n")
	}
	if p := m.d.Log.Path(); p != "" {
		b.WriteString(sDim.Render(" Log: "+p) + "\n")
	}
	b.WriteString("\n")
	var lines []string
	for _, r := range m.order {
		o, ok := m.outcomes[r.ID]
		if !ok {
			continue
		}
		st := o.Status
		switch st {
		case "REMOVED":
			st = sOK.Render(fmt.Sprintf("%-8s", st))
		case "DRYRUN":
			st = sWarn.Render(fmt.Sprintf("%-8s", st))
		case "FAILED":
			st = sErr.Render(fmt.Sprintf("%-8s", st))
		default:
			st = sDim.Render(fmt.Sprintf("%-8s", st))
		}
		freed := size(o.Freed)
		if o.Freed == 0 && o.Status != "REMOVED" {
			freed = ""
		}
		lines = append(lines, cut(fmt.Sprintf("  %s %10s  %s", st, freed, r.Name), w))
		for i, e := range o.Errors {
			if i == 2 {
				lines = append(lines, sDim.Render(fmt.Sprintf("             … %d more (see the log)", len(o.Errors)-2)))
				break
			}
			lines = append(lines, cut(sDim.Render("             "+e), w))
		}
	}
	if m.d.Info.IsWSL && !m.d.DryRun && m.freed > 0 {
		distro := m.d.Info.WSLDistro
		if distro == "" {
			distro = "<distro>"
		}
		lines = append(lines, "")
		for _, l := range strings.Split(fmt.Sprintf(catalog.WSLHint, distro), "\n") {
			lines = append(lines, sDim.Render("  "+l))
		}
	}
	b.WriteString(m.pg.render(lines, h-4))
	return b.String()
}

// wrapText breaks s into lines of at most width columns, at spaces.
func wrapText(s string, width int) []string {
	width = max(width, 20)
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && len([]rune(line))+1+len([]rune(word)) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
