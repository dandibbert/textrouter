// Package gui is TextRouter's native interface, built with MyGo's ui
// package. It only talks to the engine package and to a small Platform
// interface, so every screen can be tested without a window.
package gui

import (
	"fmt"
	"strings"
	"time"

	"github.com/dandibbert/textrouter/engine"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// DefaultAppVersion is the fallback version used when the binary was not built
// with mygo build (tests and mygo dev). Kept in sync with mygo.json.
const DefaultAppVersion = "0.2.10"

// UpdateInfo describes the desktop updater's current state for the settings UI.
type UpdateInfo struct {
	Version      string
	Enabled      bool
	AutoCheck    bool
	AutoDownload bool
	LastCheck    time.Time
}

// Platform is what the interface needs from the desktop. All methods may
// be no-ops (tests use NopPlatform).
type Platform interface {
	OpenFiles(title string, exts []string, multiple, dirs bool) []string
	SaveFile(title, name string) string
	HideWindow()
	SetTheme(theme string)
	SetHotkey(acc string) error
	// SetAppIcon changes the Dock icon to the PNG.
	SetAppIcon(png []byte)
	// OpenWindow opens a file document in a window of its own (a tab
	// dragged out of the title bar); the window runs NewDetached. saved
	// is the text last written to disk, so unsaved edits stay unsaved.
	OpenWindow(name, path, text, saved string)
	// CloseWindow is the window's close button: the main window hides and
	// keeps its documents, a window torn off a tab closes.
	CloseWindow()
	// Update runs fn on the UI thread and redraws (used after dialogs,
	// which block and so run on goroutines).
	Update(fn func())
	// UpdateInfo returns the app version and in-app updater preferences.
	UpdateInfo() UpdateInfo
	// CheckForUpdates actively checks for updates and opens the update window
	// to download and install when a newer version is available.
	CheckForUpdates()
	// SetAutoCheckUpdates toggles daily background update checks.
	SetAutoCheckUpdates(on bool)
	// SetAutoDownloadUpdates toggles automatic background downloads/installs.
	SetAutoDownloadUpdates(on bool)
}

// NopPlatform does nothing; used by tests.
type NopPlatform struct{}

func (NopPlatform) OpenFiles(string, []string, bool, bool) []string { return nil }
func (NopPlatform) SaveFile(string, string) string                  { return "" }
func (NopPlatform) HideWindow()                                     {}
func (NopPlatform) SetTheme(string)                                 {}
func (NopPlatform) SetHotkey(string) error                          { return nil }
func (NopPlatform) SetAppIcon([]byte)                               {}
func (NopPlatform) OpenWindow(string, string, string, string)       {}
func (NopPlatform) CloseWindow()                                    {}
func (NopPlatform) Update(fn func())                                { fn() }
func (NopPlatform) UpdateInfo() UpdateInfo {
	return UpdateInfo{Version: DefaultAppVersion, AutoCheck: true}
}
func (NopPlatform) CheckForUpdates()            {}
func (NopPlatform) SetAutoCheckUpdates(bool)    {}
func (NopPlatform) SetAutoDownloadUpdates(bool) {}

// Page ids of the sidebar.
const (
	PageClipboard = "clipboard"
	PageFind      = "find"
	PageBatch     = "batch"
	PageChains    = "chains"
	PageCleaners  = "cleaners"
	PageFiles     = "files"
	PageSettings  = "settings"
)

// App is the whole interface state.
type App struct {
	Lib      *engine.Library
	Platform Platform

	Page string
	Text string // the Clipboard Space text, shared by every page as the sample

	last *lastOp

	ed            *editor.State // the Clipboard Space editor; its buffer holds Text
	edVer         uint64
	edSynced      string
	view          editorPrefs
	docs          []*document
	cur           int
	inspector     string // "cleaners" or "find": the tab of the right column
	insp          inspectorState
	tr            *trail
	ws            workspace
	clipAt        time.Time
	appIcon       string
	detached      bool // a window made by tearing off a tab: it leaves the saved view options to the main window
	tabDrag       ui.Point
	closeAsk      bool // a close is waiting on the unsaved-changes dialog
	closeOpen     bool
	closeIdx      int
	openedAt      time.Time
	menus         map[string]*bool
	sheetFresh    string
	changes       []changeSpan
	changesVer    uint64
	changesAt     time.Time
	viewSaved     bool
	fontUI        fontUI
	freezeChanges bool // screenshots: no fade // screenshots only: stand-in for the native popup menu

	paletteOpen  bool
	paletteQuery string
	paletteSel   int
	paletteFresh bool

	find    findState
	batch   batchState
	chains  chainsState
	clean   cleanersState
	files   filesState
	setting settingsState

	sections  map[string]*bool
	status    string
	toast     string
	toastUndo bool
	monoEdit  bool
	writeClip func(string)
	// clipLoaded is the clipboard text last loaded into (or copied from)
	// the 剪贴板 document.
	clipSeen   bool
	clipLoaded string
	// clipPending is a newer clipboard not loaded automatically because the
	// 剪贴板 document already has content; the toolbar offers it.
	clipPending    string
	clipHasPending bool
}

type lastOp struct {
	label    string
	before   string
	after    string
	scope    string
	showDiff bool
}

// New creates the interface state.
func New(lib *engine.Library, p Platform) *App {
	if p == nil {
		p = NopPlatform{}
	}
	a := &App{Lib: lib, Platform: p, Page: PageClipboard, sections: map[string]*bool{}}
	a.find.opts = engine.FindOptions{MatchCase: true}
	if len(lib.RuleSets) > 0 {
		a.batch.setID = lib.RuleSets[0].ID
	}
	if len(lib.Chains) > 0 {
		a.chains.selID = lib.Chains[0].ID
	}
	a.clean.category = "全部"
	a.batch.showDiff = true
	a.restoreView()
	return a
}

// LoadClipboard is what explicit clipboard activations call (launch, menu bar
// icon, global shortcut) with the clipboard's text: it switches to the 剪贴板
// document and checks the clipboard against it.
//
//   - Clipboard unchanged since it was last loaded or copied from here, or
//     clipboard has no text: the document is left alone (carets, undo, edits).
//   - Workspace empty: loaded directly.
//   - Workspace already has content: kept as is (text, carets, undo); a pill
//     in the toolbar, 「剪贴板有新内容 · 载入」, loads it on click as an
//     undoable edit.
//   - Auto-read off in the settings: only switches to the document.
//
// It reports whether the document was replaced.
func (a *App) LoadClipboard(s string) bool {
	if a.cur != 0 && time.Since(a.openedAt) < 2*time.Second {
		return false // activated by opening a file: stay on it
	}
	a.ShowClipboard()
	if a.Lib.Settings.NoAutoReadClipboard {
		return false
	}
	if a.readClipboard(s) {
		a.status = "已读取剪贴板"
		return true
	}
	return false
}

// readClipboard checks s against the 剪贴板 document, which must be current,
// by the rules of LoadClipboard.
func (a *App) readClipboard(s string) bool {
	a.syncEditor()
	if a.clipSeen && s == a.clipLoaded {
		return false // nothing new on the clipboard
	}
	a.clipSeen, a.clipLoaded = true, s
	if s == "" || s == a.Text {
		a.clipHasPending, a.clipPending = false, ""
		return false
	}
	if a.Text != "" {
		// Workspace already displays content: keep it as is and offer the
		// new clipboard in a pill instead so replacing requires a click.
		a.clipPending, a.clipHasPending = s, true
		return false
	}
	a.applyClipboard(s)
	return true
}

// ActivateClipboard is for what merely brings the window forward (a Dock
// click, switching back to the app). It never leaves the document you are
// on: on a file tab, something new on the clipboard fills an empty 剪贴板
// document in the background, and is offered in the pill when it already has
// content. The menu bar icon and the global shortcut ask for the clipboard on
// purpose, and use LoadClipboard.
func (a *App) ActivateClipboard(s string) bool {
	if a.cur == 0 {
		return a.LoadClipboard(s)
	}
	if a.Lib.Settings.NoAutoReadClipboard || a.clipSeen && s == a.clipLoaded {
		return false
	}
	var replaced bool
	a.onClipDoc(func() { replaced = a.readClipboard(s) })
	if replaced {
		a.status = "剪贴板页签已换成新复制的内容"
	}
	return replaced
}

// onClipDoc runs fn with the 剪贴板 document current, then goes back to the
// document you were on, as you left it.
func (a *App) onClipDoc(fn func()) {
	back := a.cur
	changes, changesVer, changesAt := a.changes, a.changesVer, a.changesAt
	selLines, applyFx, hov := a.ws.selLines, a.ws.applyFx, a.ws.hov
	a.switchDoc(0)
	fn()
	a.switchDoc(back)
	a.changes, a.changesVer, a.changesAt = changes, changesVer, changesAt
	a.ws.selLines, a.ws.applyFx, a.ws.hov = selLines, applyFx, hov
}

// applyClipboard loads s into the 剪贴板 document as one undoable edit.
func (a *App) applyClipboard(s string) {
	a.clipHasPending, a.clipPending = false, ""
	a.replaceAll(s)
	a.clearDiffBase()
	a.changes = nil
	a.last = nil
	a.tr = nil
	a.ws.applyFx = nil
	a.ws.selLines = nil
	a.ws.find.scoped = false
	a.ws.find.pv, a.ws.find.pvSig = nil, ""
	a.ws.find.reset()
	a.clipAt = time.Now()
}

// LoadPendingClipboard loads the clipboard the pill offers (undoable).
func (a *App) LoadPendingClipboard() {
	if !a.clipHasPending {
		return
	}
	a.ShowClipboard()
	a.catchUp()
	old, before := a.tr, a.Text
	a.applyClipboard(a.clipPending)
	a.ws.editing = false
	a.tr = old // the load is a step of the same trail, so ⌘Z finds the prior content again
	a.pushStep("载入新剪贴板", nil)
	a.last = &lastOp{label: "载入新剪贴板", before: before, after: a.Text, scope: "全文"}
	a.status = "已载入新剪贴板（⌘Z 可找回当前内容）"
}

// noteCopied records text this app put on the clipboard, so the next
// activation sees nothing new and leaves the document alone.
func (a *App) noteCopied(s string) {
	a.clipSeen, a.clipLoaded = true, s
	a.clipHasPending, a.clipPending = false, ""
}

// Transform applies fn as one step of the trail: to each selection of the
// editor when there is one, else to the whole text.
func (a *App) Transform(label string, fn func(string) string) { a.transformStep(label, nil, fn) }

// transformStep is Transform that also records the chain step that redoes it
// (nil when there is none), and plays the apply animation.
func (a *App) transformStep(label string, act *engine.Step, fn func(string) string) {
	a.catchUp()
	before := a.Text
	scope := a.applyScoped(fn)
	after := a.Text
	if after == before {
		a.status = "「" + label + "」没有改变" + scope
		return
	}
	a.last = &lastOp{label: label, before: before, after: after, scope: scope}
	a.ed.DiffBase = nil
	a.markChanges(before, after)
	ins, del := engine.DiffStats(cachedDiff(before, after))
	a.status = fmt.Sprintf("已对%s应用「%s」：+%d −%d 字符", scope, label, ins, del)
	a.pushStep(label, act)
	a.ws.startApplyFx(before, after)
}

func (a *App) save() {
	if err := a.Lib.Save(); err != nil {
		a.status = "保存失败：" + err.Error()
	}
}

func (a *App) open(name string) *bool {
	b, ok := a.sections[name]
	if !ok {
		v := true
		b = &v
		a.sections[name] = b
	}
	return b
}

// navItem describes a secondary tool (opened as a sheet).
type navItem struct{ id, icon, label string }

// Tools are second-level: opened as sheets over the document from the
// Tools menu, the app menu bar or ⌘K.
var tools = []navItem{
	{PageBatch, "replace-all", "批量替换"},
	{PageChains, "workflow", "我的清理器（动作链）"},
	{PageCleaners, "library-big", "清理器库"},
	{PageFiles, "files", "批量处理文件"},
	{PageSettings, "settings-2", "设置"},
}

// header is kept for pages: title, subtitle and right-side actions.
func header(c *ui.Context, title, subtitle string, actions func()) {
	pageHeader(c, title, subtitle, actions)
}

// card is a raised panel.
func card(c *ui.Context) ui.Element { return panel(c) }

func muted(c *ui.Context, s string) ui.Element { return hint(c, s) }

// colours used for highlights in the pages' diffs.
func hlAdd(t *ui.Theme) ui.Color { return Ins }

func hlDel(t *ui.Theme) ui.Color { return Del }

func hlMatch(t *ui.Theme) ui.Color { return Hit }

// visible makes whitespace visible inside highlighted snippets.
func visible(s string) string {
	return strings.NewReplacer("\n", "↵\n", "\t", "→", "\u00a0", "⍽").Replace(s)
}

const maxPreview = 20000

// diffView shows before/after as one text with deletions struck through
// in red and insertions in green.
func diffView(c *ui.Context, before, after string) {
	t := c.Theme()
	if engine.RuneLen(before)+engine.RuneLen(after) > 2*maxPreview {
		ui.Text(c, "文本较大，只显示结果：").FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, after).Selectable().Font(editorFont).FontSize(15).LineHeight(1.65)
		return
	}
	segs := cachedDiff(before, after)
	var spans []ui.Span
	for _, s := range segs {
		switch s.Op {
		case '=':
			spans = append(spans, ui.Span{Text: s.Text})
		case '+':
			spans = append(spans, ui.Span{Text: visible(s.Text), Background: hlAdd(t)})
		case '-':
			spans = append(spans, ui.Span{Text: visible(s.Text), Background: hlDel(t), Strikethrough: true, Color: Ink, DecorationColor: Ink, DecorationThickness: strokeW})
		}
	}
	if len(spans) == 0 {
		spans = []ui.Span{{Text: " "}}
	}
	ui.RichText(c, spans...).Selectable().Font(editorFont).FontSize(15).LineHeight(1.65).TextColor(tok(c).text)
}

// diffBadge summarises a change.
func diffBadge(c *ui.Context, before, after string) {
	if before == after {
		badge(c, "无变化", toneNeutral)
		return
	}
	ins, del := engine.DiffStats(cachedDiff(before, after))
	ui.Row(c).Gap(4).Children(func() {
		if ins > 0 {
			badge(c, fmt.Sprintf("+%d", ins), toneGreen)
		}
		if del > 0 {
			badge(c, fmt.Sprintf("−%d", del), toneRed)
		}
	})
}
