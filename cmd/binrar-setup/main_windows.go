//go:build windows

// BinRAR-Setup: per-user installer and uninstaller (no administrator rights needed).
//
//	BinRAR-Setup.exe              interactive install
//	BinRAR-Setup.exe /silent      install with default options, no window
//	uninstall.exe /uninstall      remove BinRAR (added to Settings > Apps)
package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"golang.org/x/sys/windows/registry"

	"github.com/ThisIsOmi/binrar/internal/version"
)

//go:embed payload/BinRAR.exe
var payload []byte

const (
	appName     = "BinRAR"
	exeName     = "BinRAR.exe"
	uninstName  = "uninstall.exe"
	uninstKey   = `Software\Microsoft\Windows\CurrentVersion\Uninstall\BinRAR`
	progID      = "BinRAR.Archive"
	createNoWin = 0x08000000
)

var archiveExts = []string{".zip", ".rar", ".7z", ".001", ".iso", ".tar", ".gz", ".tgz", ".xz", ".txz",
	".zst", ".bz2", ".tbz2", ".lz4", ".lzma", ".br"}

var (
	colFg    = walk.RGB(0x0F, 0x17, 0x2A)
	colMuted = walk.RGB(0x47, 0x55, 0x69)
	colError = walk.RGB(0xB9, 0x1C, 0x1C)
	colOK    = walk.RGB(0x15, 0x80, 0x3D)
)

type options struct {
	dir                                       string
	startMenu, desktop, contextMenu, openWith bool
}

func defaultOptions() options {
	return options{
		dir:       filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName),
		startMenu: true, contextMenu: true, openWith: true,
	}
}

func main() {
	args := strings.Join(os.Args[1:], " ")
	switch {
	case strings.Contains(args, "/uninstall"):
		uninstallUI(strings.Contains(args, "/silent"))
	case strings.Contains(args, "/silent"):
		if err := install(defaultOptions(), func(string) {}); err != nil {
			os.Exit(1)
		}
	default:
		installUI()
	}
}

// ---------------------------------------------------------------- install

func install(o options, step func(string)) error {
	if err := os.MkdirAll(o.dir, 0o755); err != nil {
		return err
	}
	exe := filepath.Join(o.dir, exeName)

	step("Copying BinRAR…")
	if err := os.WriteFile(exe+".new", payload, 0o755); err != nil {
		return err
	}
	if err := os.Rename(exe+".new", exe); err != nil {
		os.Remove(exe + ".new")
		return errors.New("BinRAR is running. Close it and try again")
	}
	self, err := os.Executable()
	if err == nil {
		if data, err := os.ReadFile(self); err == nil {
			os.WriteFile(filepath.Join(o.dir, uninstName), data, 0o755)
		}
	}

	step("Registering with Windows…")
	uninst := filepath.Join(o.dir, uninstName)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstKey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	for name, val := range map[string]string{
		"DisplayName": appName, "DisplayVersion": version.Version, "Publisher": "ThisIsOmi",
		"DisplayIcon": exe, "InstallLocation": o.dir, "URLInfoAbout": version.Repo,
		"UninstallString":      fmt.Sprintf(`"%s" /uninstall`, uninst),
		"QuietUninstallString": fmt.Sprintf(`"%s" /uninstall /silent`, uninst),
	} {
		k.SetStringValue(name, val)
	}
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	k.SetDWordValue("EstimatedSize", uint32(len(payload)/1024))
	k.Close()

	// Always start from a clean slate so unticked options are really removed.
	removeShellIntegration()
	if o.contextMenu {
		step("Adding right-click menu…")
		for _, ext := range archiveExts {
			base := `Software\Classes\SystemFileAssociations\` + ext + `\shell\`
			setVerb(base+"BinRAR.ExtractHere", "Extract to folder with BinRAR", exe, fmt.Sprintf(`"%s" --extract-here "%%1"`, exe))
			setVerb(base+"BinRAR.Extract", "Extract with BinRAR…", exe, fmt.Sprintf(`"%s" "%%1"`, exe))
		}
		for _, base := range []string{`Software\Classes\*\shell\`, `Software\Classes\Directory\shell\`} {
			setVerb(base+"BinRAR.Compress", "Compress with BinRAR…", exe, fmt.Sprintf(`"%s" --compress "%%1"`, exe))
		}
	}
	if o.openWith {
		step("Adding BinRAR to “Open with”…")
		setDefault(`Software\Classes\`+progID, "Archive")
		setDefault(`Software\Classes\`+progID+`\DefaultIcon`, exe+",0")
		setDefault(`Software\Classes\`+progID+`\shell\open\command`, fmt.Sprintf(`"%s" "%%1"`, exe))
		for _, ext := range archiveExts {
			if k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\`+ext+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
				k.SetStringValue(progID, "")
				k.Close()
			}
		}
		if k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\Applications\`+exeName+`\SupportedTypes`, registry.SET_VALUE); err == nil {
			for _, ext := range archiveExts {
				k.SetStringValue(ext, "")
			}
			k.Close()
		}
	}
	notifyAssocChanged()

	step("Creating shortcuts…")
	removeShortcuts()
	var script []string
	if o.startMenu {
		script = append(script, shortcutPS("[Environment]::GetFolderPath('Programs')", exe))
	}
	if o.desktop {
		script = append(script, shortcutPS("[Environment]::GetFolderPath('Desktop')", exe))
	}
	if len(script) > 0 {
		powershell(strings.Join(script, "; "))
	}
	return nil
}

func setVerb(key, label, icon, command string) {
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE); err == nil {
		k.SetStringValue("MUIVerb", label)
		k.SetStringValue("Icon", icon)
		k.Close()
	}
	setDefault(key+`\command`, command)
}

func setDefault(key, value string) {
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE); err == nil {
		k.SetStringValue("", value)
		k.Close()
	}
}

func shortcutPS(folderExpr, exe string) string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	return fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path %s 'BinRAR.lnk')); `+
		`$s.TargetPath=%s; $s.WorkingDirectory=%s; $s.IconLocation=%s; $s.Description='Extract and compress archives'; $s.Save()`,
		folderExpr, q(exe), q(filepath.Dir(exe)), q(exe+",0"))
}

func powershell(script string) error {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWin}
	return cmd.Run()
}

func notifyAssocChanged() {
	syscall.NewLazyDLL("shell32.dll").NewProc("SHChangeNotify").Call(0x08000000, 0, 0, 0)
}

// ---------------------------------------------------------------- uninstall

func deleteTree(root registry.Key, path string) {
	if k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS); err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			deleteTree(root, path+`\`+n)
		}
	}
	registry.DeleteKey(root, path)
}

func removeShellIntegration() {
	cu := registry.CURRENT_USER
	for _, ext := range archiveExts {
		base := `Software\Classes\SystemFileAssociations\` + ext + `\shell\`
		deleteTree(cu, base+"BinRAR.ExtractHere")
		deleteTree(cu, base+"BinRAR.Extract")
		if k, err := registry.OpenKey(cu, `Software\Classes\`+ext+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
			k.DeleteValue(progID)
			k.Close()
		}
	}
	deleteTree(cu, `Software\Classes\*\shell\BinRAR.Compress`)
	deleteTree(cu, `Software\Classes\Directory\shell\BinRAR.Compress`)
	deleteTree(cu, `Software\Classes\`+progID)
	deleteTree(cu, `Software\Classes\Applications\`+exeName)
}

func removeShortcuts() {
	powershell(`foreach($f in @([Environment]::GetFolderPath('Programs'),[Environment]::GetFolderPath('Desktop'))){` +
		`$p=Join-Path $f 'BinRAR.lnk'; if(Test-Path $p){Remove-Item $p -Force}}`)
}

func uninstall() (string, error) {
	dir := ""
	if k, err := registry.OpenKey(registry.CURRENT_USER, uninstKey, registry.QUERY_VALUE); err == nil {
		dir, _, _ = k.GetStringValue("InstallLocation")
		k.Close()
	}
	if dir == "" {
		self, _ := os.Executable()
		dir = filepath.Dir(self)
	}
	if err := os.Remove(filepath.Join(dir, exeName)); err != nil && !os.IsNotExist(err) {
		return dir, errors.New("BinRAR is running. Close it and try again")
	}
	removeShellIntegration()
	notifyAssocChanged()
	removeShortcuts()
	deleteTree(registry.CURRENT_USER, uninstKey)
	// Only BinRAR's own files are removed; the folder goes only if it is then empty.
	cmd := exec.Command("cmd.exe", "/c", fmt.Sprintf(`ping -n 3 127.0.0.1 >nul & del /f /q "%s" & rmdir "%s"`,
		filepath.Join(dir, uninstName), dir))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWin}
	cmd.Start()
	return dir, nil
}

func uninstallUI(silent bool) {
	if silent {
		uninstall()
		return
	}
	if walk.MsgBox(nil, "Uninstall BinRAR", "Remove BinRAR, its shortcuts and right-click menu entries?\n\nYour files and archives are not touched.",
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
		return
	}
	if _, err := uninstall(); err != nil {
		walk.MsgBox(nil, "Uninstall BinRAR", err.Error(), walk.MsgBoxIconError)
		return
	}
	walk.MsgBox(nil, "Uninstall BinRAR", "BinRAR has been removed.", walk.MsgBoxIconInformation)
}

// ---------------------------------------------------------------- installer window

func installUI() {
	o := defaultOptions()
	var (
		mw                                    *walk.MainWindow
		dirEdit                               *walk.LineEdit
		cbStart, cbDesk, cbCtx, cbOpen, cbRun *walk.CheckBox
		optsBox, doneBox                      *walk.Composite
		status                                *walk.Label
		installBtn, closeBtn, changeBtn       *walk.PushButton
		title, subtitle                       *walk.Label
		installed                             bool
	)
	heading := Font{Family: "Segoe UI Semibold", PointSize: 10}
	upgrade := false
	if k, err := registry.OpenKey(registry.CURRENT_USER, uninstKey, registry.QUERY_VALUE); err == nil {
		if d, _, e := k.GetStringValue("InstallLocation"); e == nil && d != "" {
			o.dir, upgrade = d, true
		}
		k.Close()
	}
	actionText := "Install"
	if upgrade {
		actionText = "Update"
	}

	finish := func() {
		if cbRun.Checked() {
			exec.Command(filepath.Join(o.dir, exeName)).Start()
		}
		mw.Close()
	}
	run := func() {
		if installed {
			finish()
			return
		}
		dir := strings.TrimSpace(dirEdit.Text())
		if !strings.EqualFold(filepath.Base(dir), appName) {
			dir = filepath.Join(dir, appName)
		}
		o.dir = dir
		o.startMenu, o.desktop, o.contextMenu, o.openWith = cbStart.Checked(), cbDesk.Checked(), cbCtx.Checked(), cbOpen.Checked()
		for _, w := range []walk.Widget{installBtn, changeBtn, dirEdit, cbStart, cbDesk, cbCtx, cbOpen} {
			w.SetEnabled(false)
		}
		status.SetTextColor(colMuted)
		go func() {
			err := install(o, func(s string) { mw.Synchronize(func() { status.SetText(s) }) })
			mw.Synchronize(func() {
				if err != nil {
					status.SetTextColor(colError)
					status.SetText("Couldn’t install: " + err.Error())
					for _, w := range []walk.Widget{installBtn, changeBtn, dirEdit, cbStart, cbDesk, cbCtx, cbOpen} {
						w.SetEnabled(true)
					}
					return
				}
				installed = true
				optsBox.SetVisible(false)
				doneBox.SetVisible(true)
				title.SetText("BinRAR is ready")
				subtitle.SetText("Find it in the Start menu, or right-click any archive.")
				status.SetTextColor(colOK)
				status.SetText("Installed in " + o.dir)
				closeBtn.SetVisible(false)
				installBtn.SetText("Finish")
				installBtn.SetEnabled(true)
				installBtn.SetFocus()
			})
		}()
	}

	err := MainWindow{
		AssignTo:   &mw,
		Title:      "BinRAR Setup",
		Icon:       "2",
		Font:       Font{Family: "Segoe UI", PointSize: 10},
		Background: SolidColorBrush{Color: walk.RGB(255, 255, 255)},
		Size:       Size{Width: 560, Height: 470},
		MinSize:    Size{Width: 520, Height: 440},
		Layout:     VBox{Margins: Margins{Left: 28, Top: 22, Right: 28, Bottom: 22}, Spacing: 10},
		Children: []Widget{
			Label{AssignTo: &title, Text: actionText + " BinRAR " + version.Version, Font: Font{Family: "Segoe UI Semibold", PointSize: 16}, TextColor: colFg},
			Label{AssignTo: &subtitle, Text: "Installs for your Windows account only. No administrator rights needed.", TextColor: colMuted},
			VSpacer{Size: 6},
			Composite{AssignTo: &optsBox, Layout: VBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
				Label{Text: "Install location", Font: heading, TextColor: colFg},
				Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
					LineEdit{AssignTo: &dirEdit, Text: o.dir},
					PushButton{AssignTo: &changeBtn, Text: "Change…", OnClicked: func() {
						dlg := &walk.FileDialog{Title: "Choose where to install BinRAR"}
						if ok, _ := dlg.ShowBrowseFolder(mw); ok {
							dirEdit.SetText(filepath.Join(dlg.FilePath, appName))
						}
					}},
				}},
				VSpacer{Size: 6},
				Label{Text: "Options", Font: heading, TextColor: colFg},
				CheckBox{AssignTo: &cbStart, Text: "Add to the Start menu", Checked: o.startMenu},
				CheckBox{AssignTo: &cbDesk, Text: "Add a desktop shortcut", Checked: o.desktop},
				CheckBox{AssignTo: &cbCtx, Text: "Add “Extract” and “Compress” to the right-click menu", Checked: o.contextMenu},
				CheckBox{AssignTo: &cbOpen, Text: "Show BinRAR in “Open with” for archives and ISO files", Checked: o.openWith},
			}},
			Composite{AssignTo: &doneBox, Visible: false, Layout: VBox{MarginsZero: true}, Children: []Widget{
				CheckBox{AssignTo: &cbRun, Text: "Open BinRAR now", Checked: true},
			}},
			Label{AssignTo: &status, Text: " ", TextColor: colMuted, EllipsisMode: EllipsisPath},
			VSpacer{},
			Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
				HSpacer{},
				PushButton{AssignTo: &closeBtn, Text: "Cancel", MinSize: Size{Width: 110, Height: 34}, OnClicked: func() { mw.Close() }},
				PushButton{AssignTo: &installBtn, Text: actionText, MinSize: Size{Width: 130, Height: 34}, OnClicked: run},
			}},
		},
	}.Create()
	if err != nil {
		walk.MsgBox(nil, "BinRAR Setup", err.Error(), walk.MsgBoxIconError)
		return
	}
	installBtn.SetFocus()
	mw.Run()
}
