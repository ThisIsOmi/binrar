//go:build windows

// BinRAR desktop app (Windows).
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"github.com/ThisIsOmi/binrar/internal/archive"
)

// Design tokens (Swiss / minimal, light). Text colors meet 4.5:1 on white.
var (
	colBg      = walk.RGB(0xFF, 0xFF, 0xFF)
	colFg      = walk.RGB(0x0F, 0x17, 0x2A) // slate-900
	colMuted   = walk.RGB(0x47, 0x55, 0x69) // slate-600
	colPrimary = walk.RGB(0x25, 0x63, 0xEB) // blue-600
	colTint    = walk.RGB(0xEF, 0xF4, 0xFF) // primary tint for the selected drop zone
	colLine    = walk.RGB(0x94, 0xA3, 0xB8) // slate-400, 3:1 against white for the dashed outline
	colError   = walk.RGB(0xB9, 0x1C, 0x1C) // red-700
	colSuccess = walk.RGB(0x15, 0x80, 0x3D) // green-700
)

type formatChoice struct{ ext, label string }

var formats = []formatChoice{
	{".tar.zst", "TAR.ZST  —  smallest  (opens in Windows 11, 7-Zip, WinRAR)"},
	{".zip", "ZIP  —  opens on any computer, larger files"},
	{".tar.gz", "TAR.GZ  —  for older tools"},
	{".tar", "TAR  —  no compression, fastest"},
}

var levels = []struct {
	level int
	label string
}{
	{archive.LevelMaximum, "Maximum  —  smallest file (recommended)"},
	{archive.LevelFast, "Fast  —  about 3× quicker, larger file"},
}

type app struct {
	mw                         *walk.MainWindow
	rbExtract, rbCompress      *walk.RadioButton
	drop                       *walk.CustomWidget
	chooseFolder, viewBtn      *walk.PushButton
	actionsRow                 *walk.Composite
	logo                       *walk.ImageView
	destLabel                  *walk.Label
	dest                       *walk.LineEdit
	destBtn                    *walk.PushButton
	fmtRow, passRow            *walk.Composite
	format, level              *walk.ComboBox
	pass                       *walk.LineEdit
	progressBox                *walk.Composite
	bar                        *walk.ProgressBar
	progLine, fileLine         *walk.Label
	resultBox                  *walk.Composite
	result                     *walk.Label
	openBtn                    *walk.PushButton
	primary, cancel            *walk.PushButton
	fontTitle, fontBody, fontB *walk.Font

	sources     []string
	srcInfo     atomic.Value // string: size / type line shown in the drop zone
	job         *archive.Job
	running     bool
	lastOut     string // folder or file to reveal with "Open folder"
	revealSel   bool   // true = select the file in Explorer
	destTouched bool   // user picked a destination themselves
}

func (a *app) extractMode() bool { return a.rbExtract.Checked() }

// ---------------------------------------------------------------- state

func (a *app) setMode(extract bool) {
	a.rbExtract.SetChecked(extract)
	a.rbCompress.SetChecked(!extract)
	a.applyMode()
}

// applyMode shows only the options that matter for the current task.
func (a *app) applyMode() {
	ex := a.extractMode()
	a.fmtRow.SetVisible(!ex)
	a.passRow.SetVisible(ex)
	if ex {
		a.destLabel.SetText("Extract to")
		a.primary.SetText("Extract")
	} else {
		a.destLabel.SetText("Save archive in")
		a.primary.SetText("Compress")
	}
	// a selection made for the other task no longer applies
	if ex && len(a.sources) > 0 && !(len(a.sources) == 1 && archive.DetectFormat(a.sources[0]) != "") {
		a.setSources(nil)
	}
	a.hideResult()
	a.refreshActions()
	a.drop.Invalidate()
}

// refreshActions shows "Choose folder…" when compressing and "View contents" once an archive is chosen.
func (a *app) refreshActions() {
	// Decide from state, not from Visible(): Windows reports a child as hidden while its row is hidden.
	ex := a.extractMode()
	showFolder := !ex
	showView := ex && len(a.sources) == 1
	a.chooseFolder.SetVisible(showFolder)
	a.viewBtn.SetVisible(showView)
	a.actionsRow.SetVisible(showFolder || showView)
}

func (a *app) setSources(paths []string) {
	a.sources = paths
	a.srcInfo.Store("")
	a.hideResult()
	a.refreshActions()
	if len(paths) == 0 {
		a.drop.Invalidate()
		return
	}
	first := paths[0]
	if a.extractMode() {
		a.dest.SetText(filepath.Join(filepath.Dir(first), archiveBaseName(first)))
	} else if a.dest.Text() == "" || !a.destTouched {
		a.dest.SetText(filepath.Dir(strings.TrimRight(first, `\/`)))
	}
	a.drop.Invalidate()
	go a.measure(paths, a.extractMode()) // folder sizes can take a moment; never block the UI
}

func (a *app) measure(paths []string, extract bool) {
	var total int64
	files := 0
	for _, p := range paths {
		filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if info, e := d.Info(); e == nil {
					total += info.Size()
					files++
				}
			}
			return nil
		})
	}
	kind := "file"
	if extract {
		kind = strings.ToUpper(strings.TrimPrefix(archive.DetectFormat(paths[0]), ".")) + " archive"
	} else if files != 1 {
		kind = fmt.Sprintf("%d files", files)
	}
	a.mw.Synchronize(func() {
		if len(a.sources) > 0 && a.sources[0] == paths[0] {
			a.srcInfo.Store(fmt.Sprintf("%s  ·  %s", archive.Human(total), kind))
			a.drop.Invalidate()
		}
	})
}

func archiveBaseName(p string) string {
	base := filepath.Base(p)
	low := strings.ToLower(base)
	for _, ext := range []string{".7z.001", ".tar.gz", ".tar.xz", ".tar.zst", ".tar.bz2", ".tar.lz4", ".tar.lzma", ".tar.br"} {
		if strings.HasSuffix(low, ext) {
			return base[:len(base)-len(ext)]
		}
	}
	base = strings.TrimSuffix(base, filepath.Ext(base))
	if i := strings.LastIndex(strings.ToLower(base), ".part"); i > 0 { // game.part1.rar
		base = base[:i]
	}
	return base
}

// ---------------------------------------------------------------- drop zone painting

func (a *app) paintDrop(c *walk.Canvas, _ walk.Rectangle) error {
	b := a.drop.ClientBoundsPixels()
	dpi := a.drop.DPI()
	px := func(v int) int { return walk.IntFrom96DPI(v, dpi) }
	bg, _ := walk.NewSolidColorBrush(colBg)
	defer bg.Dispose()
	c.FillRectanglePixels(bg, b)

	r := walk.Rectangle{X: b.X + px(1), Y: b.Y + px(1), Width: b.Width - px(3), Height: b.Height - px(3)}
	round := walk.Size{Width: px(12), Height: px(12)}
	selected := len(a.sources) > 0
	if selected {
		tint, _ := walk.NewSolidColorBrush(colTint)
		defer tint.Dispose()
		c.FillRoundedRectanglePixels(tint, r, round)
		pb, _ := walk.NewSolidColorBrush(colPrimary)
		defer pb.Dispose()
		pen, _ := walk.NewGeometricPen(walk.PenSolid, px(2), pb)
		defer pen.Dispose()
		c.DrawRoundedRectanglePixels(pen, r, round)
	} else {
		pen, _ := walk.NewCosmeticPen(walk.PenDash, colLine)
		defer pen.Dispose()
		c.DrawRoundedRectanglePixels(pen, r, round)
	}

	center := walk.TextCenter | walk.TextSingleLine | walk.TextEndEllipsis | walk.TextVCenter
	mid := r.Y + r.Height/2
	line := func(text string, font *walk.Font, col walk.Color, y, h int) {
		c.DrawTextPixels(text, font, col, walk.Rectangle{X: r.X + px(16), Y: y, Width: r.Width - px(32), Height: h}, center)
	}
	if !selected {
		head := "Drop files or a folder here to compress"
		if a.extractMode() {
			head = "Drop an archive here to extract"
		}
		line(head, a.fontB, colFg, mid-px(22), px(24))
		hint := "or click to choose files (Ctrl+O)"
		if a.extractMode() {
			hint = "or click to choose one (Ctrl+O)  ·  RAR, 7Z, ZIP, ISO, TAR and more"
		}
		line(hint, a.fontBody, colMuted, mid+px(2), px(22))
		return nil
	}
	name := filepath.Base(strings.TrimRight(a.sources[0], `\/`))
	if len(a.sources) > 1 {
		name = fmt.Sprintf("%s  +%d more", name, len(a.sources)-1)
	}
	info, _ := a.srcInfo.Load().(string)
	if info == "" {
		info = "Measuring…"
	}
	line(name, a.fontB, colFg, mid-px(22), px(24))
	line(info+"  ·  click to change (Ctrl+O)", a.fontBody, colMuted, mid+px(2), px(22))
	return nil
}

// ---------------------------------------------------------------- pickers

func (a *app) browse() {
	if a.running {
		return
	}
	dlg := &walk.FileDialog{}
	if a.extractMode() {
		dlg.Title = "Choose an archive to extract"
		dlg.Filter = "Archives and disc images|*.zip;*.rar;*.7z;*.001;*.iso;*.img;*.tar;*.gz;*.tgz;*.xz;*.txz;*.zst;*.bz2;*.lz4;*.lzma;*.br|All files|*.*"
		if ok, _ := dlg.ShowOpen(a.mw); ok {
			a.setSources([]string{dlg.FilePath})
		}
		return
	}
	dlg.Title = "Choose files to compress"
	if ok, _ := dlg.ShowOpenMultiple(a.mw); ok {
		a.setSources(dlg.FilePaths)
	}
}

func (a *app) browseFolder() {
	dlg := &walk.FileDialog{Title: "Choose a folder to compress"}
	if ok, _ := dlg.ShowBrowseFolder(a.mw); ok {
		a.setSources([]string{dlg.FilePath})
	}
}

func (a *app) browseDest() {
	dlg := &walk.FileDialog{Title: "Choose where to save (any drive)"}
	if ok, _ := dlg.ShowBrowseFolder(a.mw); ok {
		a.dest.SetText(dlg.FilePath)
		a.destTouched = true
	}
}

func (a *app) dropped(files []string) {
	if a.running || len(files) == 0 {
		return
	}
	a.setMode(len(files) == 1 && archive.DetectFormat(files[0]) != "")
	a.setSources(files)
}

// ---------------------------------------------------------------- run

func (a *app) setBusy(on bool) {
	a.running = on
	a.primary.SetVisible(!on)
	a.cancel.SetVisible(on)
	a.cancel.SetEnabled(on)
	for _, w := range []walk.Widget{a.rbExtract, a.rbCompress, a.chooseFolder, a.viewBtn, a.dest, a.destBtn, a.format, a.level, a.pass} {
		w.SetEnabled(!on)
	}
	if !on {
		a.level.SetEnabled(formats[max(a.format.CurrentIndex(), 0)].ext != ".tar")
	}
	if on {
		a.drop.SetCursor(walk.CursorArrow())
	} else {
		a.drop.SetCursor(walk.CursorHand())
	}
}

func (a *app) hideResult() {
	if a.resultBox != nil && !a.running {
		a.resultBox.SetVisible(false)
		a.progressBox.SetVisible(false)
	}
}

func (a *app) showResult(ok bool, msg string, canOpen bool) {
	a.result.SetText(msg)
	if ok {
		a.result.SetTextColor(colSuccess)
	} else {
		a.result.SetTextColor(colError)
	}
	a.openBtn.SetVisible(canOpen)
	a.resultBox.SetVisible(true)
}

func (a *app) start() { a.run(nil) }

// viewContents opens the archive browser; it can start a full or partial extraction.
func (a *app) viewContents() {
	if a.running || len(a.sources) != 1 {
		return
	}
	sel, extract := showContents(a.mw, a.sources[0], a.pass.Text())
	if extract {
		a.run(sel)
	}
}

// run extracts or compresses; only (extract mode) limits extraction to those archive entries.
func (a *app) run(only []string) {
	if a.running {
		return
	}
	dest := strings.TrimSpace(a.dest.Text())
	switch {
	case len(a.sources) == 0:
		a.showResult(false, "Choose what to "+strings.ToLower(a.primary.Text())+" first.", false)
		return
	case dest == "":
		a.showResult(false, "Choose where to save the result.", false)
		return
	}
	j := &archive.Job{Password: a.pass.Text(), Only: only}
	a.job = j
	extract := a.extractMode()
	ext := formats[max(a.format.CurrentIndex(), 0)].ext
	sources := append([]string(nil), a.sources...)

	var outFile string
	if !extract {
		name := "Archive"
		if len(sources) == 1 {
			name = filepath.Base(strings.TrimRight(sources[0], `\/`))
			if st, e := os.Stat(sources[0]); e == nil && !st.IsDir() {
				name = strings.TrimSuffix(name, filepath.Ext(name))
			}
		}
		outFile = filepath.Join(dest, name+ext)
	}

	a.setBusy(true)
	a.resultBox.SetVisible(false)
	a.progressBox.SetVisible(true)
	a.bar.SetValue(0)
	a.progLine.SetText("Starting…")
	if len(only) > 0 {
		a.progLine.SetText(fmt.Sprintf("Extracting %d selected item(s)…", len(only)))
	}
	a.fileLine.SetText(" ")
	started := time.Now()

	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				a.mw.Synchronize(func() { a.updateProgress(j, started) })
			}
		}
	}()

	go func() {
		var err error
		if extract {
			err = j.Extract(sources[0], dest)
		} else {
			err = j.Compress(sources, outFile, levels[max(a.level.CurrentIndex(), 0)].level)
		}
		close(stop)
		elapsed := time.Since(started).Round(time.Second)
		a.mw.Synchronize(func() {
			a.setBusy(false)
			a.progressBox.SetVisible(err == nil)
			switch {
			case err == archive.ErrCancelled:
				a.progressBox.SetVisible(false)
				a.showResult(false, "Cancelled. Partly written files were removed.", false)
			case err != nil:
				a.showResult(false, "Couldn’t finish: "+firstLine(err.Error()), false)
				if strings.Contains(err.Error(), "\n") {
					walk.MsgBox(a.mw, "BinRAR", err.Error(), walk.MsgBoxIconError)
				}
			default:
				a.bar.SetValue(1000)
				a.progLine.SetText(fmt.Sprintf("100%%  ·  %s in %s", archive.Human(j.Done()), fmtDur(elapsed)))
				a.fileLine.SetText(" ")
				if extract {
					a.lastOut, a.revealSel = dest, false
					what := "Extracted to "
					if len(only) > 0 {
						what = fmt.Sprintf("Extracted %d selected item(s) to ", len(only))
					}
					a.showResult(true, what+dest, true)
				} else {
					a.lastOut, a.revealSel = outFile, true
					a.showResult(true, "Saved "+filepath.Base(outFile), true)
				}
				a.openBtn.SetFocus()
			}
		})
	}()
}

func (a *app) updateProgress(j *archive.Job, started time.Time) {
	done, total := j.Done(), j.Total
	if total <= 0 {
		return
	}
	frac := float64(min(done, total)) / float64(total)
	a.bar.SetValue(int(frac * 1000))
	el := time.Since(started).Seconds()
	speed := float64(done) / max(el, 0.001)
	left := ""
	if speed > 0 && done > 0 && el > 2 {
		left = "  ·  " + fmtDur(time.Duration(float64(total-done)/speed)*time.Second) + " left"
	}
	a.progLine.SetText(fmt.Sprintf("%d%%  ·  %s of %s  ·  %s/s%s",
		int(frac*100), archive.Human(done), archive.Human(total), archive.Human(int64(speed)), left))
	cur, _ := j.Current.Load().(string)
	a.fileLine.SetText(shorten(cur, 90))
}

func fmtDur(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

// reveal opens Explorer at the result. ShellExecute is the reliable way to do this.
func reveal(path string, selectFile bool) {
	args := `"` + path + `"`
	if selectFile {
		args = `/select,"` + path + `"`
	}
	shell := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	verb, _ := syscall.UTF16PtrFromString("open")
	exe, _ := syscall.UTF16PtrFromString("explorer.exe")
	arg, _ := syscall.UTF16PtrFromString(args)
	shell.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(exe)), uintptr(unsafe.Pointer(arg)), 0, 1)
}

// ---------------------------------------------------------------- window

func main() {
	a := &app{}
	a.fontTitle, _ = walk.NewFont("Segoe UI Semibold", 17, 0)
	a.fontB, _ = walk.NewFont("Segoe UI Semibold", 11, 0)
	a.fontBody, _ = walk.NewFont("Segoe UI", 10, 0)
	levelLabels := make([]string, len(levels))
	for i, l := range levels {
		levelLabels[i] = l.label
	}
	labels := make([]string, len(formats))
	for i, f := range formats {
		labels[i] = f.label
	}
	body := Font{Family: "Segoe UI", PointSize: 10}
	muted := func(text string) Label { return Label{Text: text, TextColor: colMuted, Font: body} }
	white := SolidColorBrush{Color: colBg}

	err := MainWindow{
		AssignTo:    &a.mw,
		Title:       "BinRAR",
		Icon:        "2",
		Font:        body,
		Background:  white,
		MinSize:     Size{Width: 560, Height: 560},
		Size:        Size{Width: 640, Height: 600},
		Layout:      VBox{Margins: Margins{Left: 28, Top: 22, Right: 28, Bottom: 22}, Spacing: 10},
		OnDropFiles: a.dropped,
		Children: []Widget{
			// Header
			Composite{Layout: HBox{MarginsZero: true, Spacing: 12}, Children: []Widget{
				ImageView{AssignTo: &a.logo, MinSize: Size{Width: 44, Height: 44}, MaxSize: Size{Width: 44, Height: 44}, Mode: ImageViewModeZoom},
				Composite{Layout: VBox{MarginsZero: true, Spacing: 0}, Children: []Widget{
					Label{Text: "BinRAR", Font: Font{Family: "Segoe UI Semibold", PointSize: 17}, TextColor: colFg},
					muted("Extract and compress straight to any drive. Nothing is staged on C:."),
				}},
				HSpacer{},
			}},
			VSpacer{Size: 4},

			// Task
			Composite{Layout: HBox{MarginsZero: true, Spacing: 18}, Children: []Widget{
				Label{Text: "Task", Font: Font{Family: "Segoe UI Semibold", PointSize: 10}, TextColor: colFg},
				RadioButton{AssignTo: &a.rbExtract, Text: "&Extract an archive", OnClicked: a.applyMode},
				RadioButton{AssignTo: &a.rbCompress, Text: "&Compress files", OnClicked: a.applyMode},
				HSpacer{},
			}},

			// Drop zone (click = browse; buttons below are the keyboard alternative)
			CustomWidget{
				AssignTo:            &a.drop,
				MinSize:             Size{Height: 120},
				PaintPixels:         a.paintDrop,
				InvalidatesOnResize: true,
				PaintMode:           PaintBuffered,
				OnMouseDown: func(x, y int, b walk.MouseButton) {
					if b == walk.LeftButton {
						a.browse()
					}
				},
			},
			Composite{AssignTo: &a.actionsRow, Visible: false, Layout: HBox{MarginsZero: true}, Children: []Widget{
				PushButton{AssignTo: &a.chooseFolder, Text: "Choose a folder instead…", OnClicked: a.browseFolder, Visible: false},
				HSpacer{},
				PushButton{AssignTo: &a.viewBtn, Text: "&View contents…", OnClicked: a.viewContents, Visible: false, MinSize: Size{Width: 140}},
			}},
			VSpacer{Size: 4},

			// Destination
			Composite{Layout: VBox{MarginsZero: true, Spacing: 4}, Children: []Widget{
				Label{AssignTo: &a.destLabel, Text: "Extract to", Font: Font{Family: "Segoe UI Semibold", PointSize: 10}, TextColor: colFg},
				Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
					LineEdit{AssignTo: &a.dest, OnEditingFinished: func() { a.destTouched = true }},
					PushButton{AssignTo: &a.destBtn, Text: "Change…", OnClicked: a.browseDest},
				}},
			}},

			// Compress-only option
			Composite{AssignTo: &a.fmtRow, Visible: false, Layout: VBox{MarginsZero: true, Spacing: 4}, Children: []Widget{
				Label{Text: "Format", Font: Font{Family: "Segoe UI Semibold", PointSize: 10}, TextColor: colFg},
				ComboBox{AssignTo: &a.format, Model: labels, CurrentIndex: 0, OnCurrentIndexChanged: func() {
					if a.level != nil { // plain TAR has nothing to tune
						a.level.SetEnabled(formats[max(a.format.CurrentIndex(), 0)].ext != ".tar")
					}
				}},
				VSpacer{Size: 4},
				Label{Text: "Compression", Font: Font{Family: "Segoe UI Semibold", PointSize: 10}, TextColor: colFg},
				ComboBox{AssignTo: &a.level, Model: levelLabels, CurrentIndex: 0},
			}},

			// Extract-only option
			Composite{AssignTo: &a.passRow, Layout: VBox{MarginsZero: true, Spacing: 4}, Children: []Widget{
				Label{Text: "Password", Font: Font{Family: "Segoe UI Semibold", PointSize: 10}, TextColor: colFg},
				LineEdit{AssignTo: &a.pass, PasswordMode: true},
				muted("Only needed for protected archives."),
			}},

			// Progress (shown while working)
			Composite{AssignTo: &a.progressBox, Visible: false, Layout: VBox{MarginsZero: true, Spacing: 4}, Children: []Widget{
				ProgressBar{AssignTo: &a.bar, MaxValue: 1000, MinSize: Size{Height: 8}, MaxSize: Size{Height: 8}},
				Label{AssignTo: &a.progLine, Text: " ", TextColor: colFg},
				Label{AssignTo: &a.fileLine, Text: " ", TextColor: colMuted, EllipsisMode: EllipsisPath},
			}},

			// Result (inline, no pop-ups)
			Composite{AssignTo: &a.resultBox, Visible: false, Layout: HBox{MarginsZero: true}, Children: []Widget{
				Label{AssignTo: &a.result, Text: " ", Font: Font{Family: "Segoe UI Semibold", PointSize: 10}, EllipsisMode: EllipsisPath},
				HSpacer{},
				PushButton{AssignTo: &a.openBtn, Text: "&Open folder", OnClicked: func() { reveal(a.lastOut, a.revealSel) }},
			}},

			VSpacer{},

			// Footer
			Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
				HSpacer{},
				PushButton{AssignTo: &a.cancel, Text: "Cancel", Visible: false, MinSize: Size{Width: 120, Height: 34},
					OnClicked: func() {
						if a.job != nil {
							a.cancel.SetEnabled(false)
							a.progLine.SetText("Cancelling…")
							a.job.Cancel()
						}
					}},
				PushButton{AssignTo: &a.primary, Text: "Extract", MinSize: Size{Width: 140, Height: 34}, OnClicked: a.start},
			}},
		},
	}.Create()
	if err != nil {
		walk.MsgBox(nil, "BinRAR", err.Error(), walk.MsgBoxIconError)
		return
	}
	a.drop.SetCursor(walk.CursorHand())
	if icon, err := walk.NewIconFromResourceIdWithSize(2, walk.Size{Width: 64, Height: 64}); err == nil {
		a.logo.SetImage(icon)
	}
	open := walk.NewAction()
	open.SetShortcut(walk.Shortcut{Modifiers: walk.ModControl, Key: walk.KeyO})
	open.Triggered().Attach(a.browse)
	a.mw.ShortcutActions().Add(open)
	a.setMode(true)

	// Launched from Explorer's right-click menu or with files dropped on the .exe
	args := os.Args[1:]
	switch {
	case len(args) > 1 && args[0] == "--compress":
		a.setMode(false)
		a.setSources(args[1:])
	case len(args) > 1 && args[0] == "--extract-here":
		a.dropped(args[1:])
		if a.extractMode() {
			a.start()
		}
	case len(args) > 0:
		a.dropped(args)
	}
	a.mw.Run()
}
