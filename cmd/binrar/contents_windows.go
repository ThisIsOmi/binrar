//go:build windows

package main

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"github.com/ThisIsOmi/binrar/internal/archive"
)

// ---------------------------------------------------------------- folder tree

type node struct {
	name, full string
	dir        bool
	size       int64 // -1 = unknown
	files      int
	mod        time.Time
	parent     *node
	kids       map[string]*node
}

func buildTree(entries []archive.Entry) *node {
	root := &node{dir: true, kids: map[string]*node{}}
	for _, e := range entries {
		parts := strings.Split(e.Name, "/")
		cur := root
		for i, p := range parts {
			if p == "" {
				continue
			}
			last := i == len(parts)-1
			n, ok := cur.kids[p]
			if !ok {
				n = &node{name: p, full: path.Join(cur.full, p), parent: cur, dir: !last || e.Dir}
				if n.dir {
					n.kids = map[string]*node{}
				}
				cur.kids[p] = n
			}
			if !last && n.kids == nil { // a malformed archive used a file name as a folder
				n.dir, n.kids = true, map[string]*node{}
			}
			if last && !e.Dir {
				n.size, n.mod = e.Size, e.Modified
			} else if last {
				n.mod = e.Modified
			}
			cur = n
		}
	}
	var sum func(n *node)
	sum = func(n *node) {
		if !n.dir {
			n.files = 1
			return
		}
		n.size, n.files = 0, 0
		for _, k := range n.kids {
			sum(k)
			if k.size > 0 {
				n.size += k.size
			}
			n.files += k.files
		}
	}
	sum(root)
	return root
}

func (n *node) all(out *[]*node) {
	for _, k := range n.kids {
		*out = append(*out, k)
		if k.dir {
			k.all(out)
		}
	}
}

// ---------------------------------------------------------------- table model

type contentsModel struct {
	walk.TableModelBase
	walk.SorterBase
	rows  []*node
	flat  bool // search results show full paths
	col   int
	order walk.SortOrder
}

func (m *contentsModel) RowCount() int { return len(m.rows) }

func (m *contentsModel) Value(row, col int) interface{} {
	n := m.rows[row]
	switch col {
	case 0:
		if m.flat {
			return strings.ReplaceAll(n.full, "/", `\`)
		}
		return n.name
	case 1:
		if n.size < 0 {
			return "—"
		}
		return archive.Human(n.size)
	case 2:
		if n.dir {
			return fmt.Sprintf("Folder · %s files", commas(n.files))
		}
		if ext := strings.TrimPrefix(filepath.Ext(n.name), "."); ext != "" {
			return strings.ToUpper(ext) + " file"
		}
		return "File"
	case 3:
		if n.mod.IsZero() {
			return ""
		}
		return n.mod.Local().Format("02 Jan 2006  15:04")
	}
	return ""
}

func (m *contentsModel) Sort(col int, order walk.SortOrder) error {
	m.col, m.order = col, order
	m.sortRows()
	m.PublishRowsReset()
	return m.SorterBase.Sort(col, order)
}

func (m *contentsModel) sortRows() {
	sort.SliceStable(m.rows, func(i, j int) bool {
		a, b := m.rows[i], m.rows[j]
		if a.dir != b.dir { // folders always first
			return a.dir
		}
		var less bool
		switch m.col {
		case 1:
			less = a.size < b.size
		case 2:
			less = strings.ToLower(filepath.Ext(a.name)) < strings.ToLower(filepath.Ext(b.name))
		case 3:
			less = a.mod.Before(b.mod)
		default:
			less = strings.ToLower(a.full) < strings.ToLower(b.full)
		}
		if m.order == walk.SortDescending {
			return !less
		}
		return less
	})
}

func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// ---------------------------------------------------------------- dialog

// showContents lets the user browse an archive. It returns the entries to extract
// (nil = everything) and whether extraction was requested.
func showContents(owner walk.Form, archivePath, password string) (selection []string, extract bool) {
	var (
		dlg                    *walk.Dialog
		tv                     *walk.TableView
		upBtn, selBtn, allBtn  *walk.PushButton
		where, summary, status *walk.Label
		search                 *walk.LineEdit
		root, cur              *node
	)
	m := &contentsModel{}
	job := &archive.Job{Password: password}
	heading := Font{Family: "Segoe UI Semibold", PointSize: 10}

	show := func(n *node) {
		cur = n
		m.flat = false
		m.rows = m.rows[:0]
		for _, k := range n.kids {
			m.rows = append(m.rows, k)
		}
		m.sortRows()
		m.PublishRowsReset()
		upBtn.SetEnabled(n.parent != nil)
		loc := `\` + strings.ReplaceAll(n.full, "/", `\`)
		where.SetText(filepath.Base(archivePath) + "  " + loc)
	}
	applySearch := func() {
		if root == nil {
			return
		}
		q := strings.ToLower(strings.TrimSpace(search.Text()))
		if q == "" {
			show(cur)
			return
		}
		var all []*node
		root.all(&all)
		m.rows = m.rows[:0]
		for _, n := range all {
			if strings.Contains(strings.ToLower(n.full), q) {
				m.rows = append(m.rows, n)
			}
		}
		m.flat = true
		m.sortRows()
		m.PublishRowsReset()
		where.SetText(fmt.Sprintf("%s matches for “%s”", commas(len(m.rows)), search.Text()))
		upBtn.SetEnabled(false)
	}
	updateSelection := func() {
		idx := tv.SelectedIndexes()
		selBtn.SetEnabled(len(idx) > 0)
		if len(idx) == 0 {
			if root != nil {
				summary.SetText(fmt.Sprintf("%s files  ·  %s unpacked", commas(root.files), archive.Human(root.size)))
			}
			return
		}
		var size int64
		files := 0
		for _, i := range idx {
			if i < len(m.rows) {
				size += max(m.rows[i].size, 0)
				files += m.rows[i].files
			}
		}
		summary.SetText(fmt.Sprintf("%s selected  ·  %s files  ·  %s", commas(len(idx)), commas(files), archive.Human(size)))
	}

	err := Dialog{
		AssignTo: &dlg,
		Title:    "Contents — " + filepath.Base(archivePath),
		Icon:     "2",
		Font:     Font{Family: "Segoe UI", PointSize: 10},
		MinSize:  Size{Width: 720, Height: 520},
		Size:     Size{Width: 860, Height: 600},
		Layout:   VBox{Margins: Margins{Left: 20, Top: 16, Right: 20, Bottom: 16}, Spacing: 10},
		Children: []Widget{
			Composite{Layout: HBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
				PushButton{AssignTo: &upBtn, Text: "↑  Up", Enabled: false, MaxSize: Size{Width: 80},
					OnClicked: func() {
						if cur != nil && cur.parent != nil {
							show(cur.parent)
						}
					}},
				Label{AssignTo: &where, Text: filepath.Base(archivePath), Font: heading, TextColor: colFg, EllipsisMode: EllipsisPath},
				HSpacer{},
				LineEdit{AssignTo: &search, CueBanner: "Search all files", MinSize: Size{Width: 220}, MaxSize: Size{Width: 260},
					OnTextChanged: applySearch},
			}},
			TableView{
				AssignTo:            &tv,
				Model:               m,
				MultiSelection:      true,
				AlternatingRowBG:    true,
				LastColumnStretched: true,
				Columns: []TableViewColumn{
					{Title: "Name", Width: 380},
					{Title: "Size", Width: 90, Alignment: AlignFar},
					{Title: "Type", Width: 150},
					{Title: "Modified", Width: 140},
				},
				OnItemActivated: func() { // double-click / Enter opens a folder
					i := tv.CurrentIndex()
					if i >= 0 && i < len(m.rows) && m.rows[i].dir {
						n := m.rows[i]
						search.SetText("")
						show(n)
					}
				},
				OnSelectedIndexesChanged: updateSelection,
			},
			Label{AssignTo: &status, Text: "Reading archive…", TextColor: colMuted},
			Composite{Layout: HBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
				Label{AssignTo: &summary, Text: " ", TextColor: colMuted},
				HSpacer{},
				PushButton{Text: "Close", MinSize: Size{Width: 100, Height: 32}, OnClicked: func() { dlg.Cancel() }},
				PushButton{AssignTo: &allBtn, Text: "Extract all", Enabled: false, MinSize: Size{Width: 120, Height: 32},
					OnClicked: func() { extract, selection = true, nil; dlg.Accept() }},
				PushButton{AssignTo: &selBtn, Text: "Extract selected", Enabled: false, MinSize: Size{Width: 140, Height: 32},
					OnClicked: func() {
						for _, i := range tv.SelectedIndexes() {
							if i < len(m.rows) {
								selection = append(selection, m.rows[i].full)
							}
						}
						extract = len(selection) > 0
						dlg.Accept()
					}},
			}},
		},
	}.Create(owner)
	if err != nil {
		walk.MsgBox(owner, "BinRAR", err.Error(), walk.MsgBoxIconError)
		return nil, false
	}

	go func() {
		entries, err := job.List(archivePath)
		dlg.Synchronize(func() {
			if err != nil {
				status.SetTextColor(colError)
				status.SetText("Couldn’t read the archive: " + firstLine(err.Error()))
				return
			}
			root = buildTree(entries)
			show(root)
			status.SetText("Double-click a folder to open it. Select items and choose Extract selected, or Ctrl+A for all.")
			allBtn.SetEnabled(true)
			updateSelection()
			tv.SetFocus()
		})
	}()
	tv.KeyDown().Attach(func(key walk.Key) {
		if key == walk.KeyA && walk.ControlDown() {
			all := make([]int, len(m.rows))
			for i := range all {
				all[i] = i
			}
			tv.SetSelectedIndexes(all)
		}
	})
	dlg.Closing().Attach(func(*bool, walk.CloseReason) { job.Cancel() })
	dlg.Run()
	return selection, extract
}
