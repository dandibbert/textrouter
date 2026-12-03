package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dandibbert/textrouter/engine"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// settle runs a few frames, as the pointer and previews take two to catch up.
func settle(tt *ui.Tester, n int) {
	for i := 0; i < n; i++ {
		tt.Frame()
	}
}

func moveTo(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q on screen: %q", text, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt, 3)
}

func rowID(t *testing.T, a *App, zh string) string {
	t.Helper()
	for _, s := range a.cleanSections() {
		for _, r := range s.rows {
			if r.name == zh {
				return r.id
			}
		}
	}
	t.Fatalf("no row %q", zh)
	return ""
}

func TestHoverPreviewThenApply(t *testing.T) {
	a, tt := newApp(t, "a   b\nc  d\nkeep")
	settle(tt, 2)
	id := rowID(t, a, "删除多余空格")
	moveTo(t, tt, "删除多余空格")
	if a.ws.hov != id {
		t.Fatalf("hover = %q, want %q", a.ws.hov, id)
	}
	pv, _ := a.shownPreview()
	if pv == nil || !tt.HasText("预览") || !tt.HasText("点击应用 · 移开即恢复") {
		t.Fatalf("no preview: %q", tt.Texts())
	}
	if a.Text != "a   b\nc  d\nkeep" {
		t.Fatalf("preview must not touch the text: %q", a.Text)
	}
	// What will go is struck through, what will come inserted.
	merged := a.ws.pvEd.st.Buffer.String()
	if !strings.Contains(merged, "··") {
		t.Errorf("deleted spaces should show as ·: %q", merged)
	}
	// Leaving the list restores the text.
	tt.Move(300, 300)
	settle(tt, 3)
	if a.ws.hov != "" {
		t.Fatalf("hover stayed: %q", a.ws.hov)
	}
	if pv, _ := a.shownPreview(); pv != nil {
		t.Fatal("preview stayed after leaving the list")
	}
	// Click applies, and the trail gains a step.
	if err := tt.Click("删除多余空格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if a.Text != "a b\nc d\nkeep" {
		t.Fatalf("applied: %q", a.Text)
	}
	if len(a.trail().steps) != 2 || a.trail().steps[1].label != "删除多余空格" {
		t.Fatalf("trail: %+v", a.trail().steps)
	}
	if a.ws.applyFx == nil {
		t.Fatal("apply animation did not start")
	}
	if !tt.HasText("原文") {
		t.Fatalf("crumbs: %q", tt.Texts())
	}
}

func TestBadgeCountMatchesAppliedResult(t *testing.T) {
	a, tt := newApp(t, "a   b\n\n\nc  d\n\n  keep  \n")
	settle(tt, 2)
	for _, s := range a.cleanSections() {
		for _, r := range s.rows {
			res := a.actionResult(r.id)
			_, fn := a.resolveAction(r.id)
			after := fn(a.Text)
			if res.after != after {
				t.Errorf("%s: preview result differs from the applied one", r.id)
			}
			want := ""
			if after != a.Text {
				want = deltaText(a.Text, after, engine.Diff(a.Text, after))
			}
			if res.delta != want {
				t.Errorf("%s: badge %q, applied change %q", r.id, res.delta, want)
			}
		}
	}
	// Cached while the text does not change; recomputed when it does.
	r1 := a.actionResult("Remove Extra Spaces")
	tt.Frame()
	if r2 := a.actionResult("Remove Extra Spaces"); r1 != r2 {
		t.Error("badge recomputed for unchanged text")
	}
	a.Text = "x  y"
	tt.Frame()
	if r3 := a.actionResult("Remove Extra Spaces"); r3 == r1 || r3.delta != "1 处" {
		t.Errorf("badge after edit: %+v", r3)
	}
}

func TestTrailUndoRedoAndJump(t *testing.T) {
	a, tt := newApp(t, "a   b\n\nc")
	settle(tt, 2)
	a.applyAction("Remove Extra Spaces")
	a.ws.applyFx = nil
	settle(tt, 1)
	a.applyAction("Uppercase")
	settle(tt, 1)
	steps := a.trail().steps
	if len(steps) != 3 || a.Text != "A B\n\nC" {
		t.Fatalf("steps %+v text %q", steps, a.Text)
	}
	a.Undo()
	if a.Text != "a b\n\nc" || !a.CanRedo() {
		t.Fatalf("undo: %q", a.Text)
	}
	a.goStep(0) // jump to 原文 without losing the later steps
	if a.Text != "a   b\n\nc" || len(a.trail().steps) != 3 {
		t.Fatalf("jump: %q %d", a.Text, len(a.trail().steps))
	}
	a.goStep(2)
	if a.Text != "A B\n\nC" {
		t.Fatalf("forward: %q", a.Text)
	}
	// Two cleaner steps can be saved as an action chain.
	if !a.canSaveChain() {
		t.Fatal("save-as-chain not offered")
	}
	n := len(a.Lib.Chains)
	a.saveTrailAsChain()
	if len(a.Lib.Chains) != n+1 || a.ws.toast.text == "" {
		t.Fatalf("chain not saved: %d, toast %q", len(a.Lib.Chains), a.ws.toast.text)
	}
}

func TestSearchWithNoResultOffersFind(t *testing.T) {
	a, tt := newApp(t, "zzzz here")
	settle(tt, 2)
	a.ws.query = "zzzz"
	settle(tt, 2)
	if !tt.HasText("没有叫「zzzz」的动作") {
		t.Fatalf("empty state: %q", tt.Texts())
	}
	if err := tt.Click("用「zzzz」新建查找替换 →"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if a.ws.tab != 1 || a.find.opts.Find != "zzzz" || a.find.modeIdx != 0 {
		t.Fatalf("tab %d find %q mode %d", a.ws.tab, a.find.opts.Find, a.find.modeIdx)
	}
}

func TestSkippedMatchesAreNotReplaced(t *testing.T) {
	a, tt := newApp(t, "x1 x2 x3")
	a.setTab(1)
	a.find.opts.Find, a.find.opts.Replace = "x", "y"
	settle(tt, 3)
	if !tt.HasText("3 处") {
		t.Fatalf("count: %q", tt.Texts())
	}
	a.ws.find.skip = map[int]bool{1: true}
	settle(tt, 2)
	if !tt.HasText("2 处") {
		t.Fatalf("included count: %q", tt.Texts())
	}
	if err := tt.Click("全部替换 ·"); err != nil {
		t.Fatal(err)
	}
	if a.Text != "y1 x2 y3" {
		t.Fatalf("replace all: %q", a.Text)
	}
}

func TestReplaceCurrentMovesToNext(t *testing.T) {
	a, tt := newApp(t, "x1 x2 x3")
	a.setTab(1)
	a.find.opts.Find, a.find.opts.Replace = "x", "y"
	settle(tt, 3)
	a.jumpTo(1)
	settle(tt, 2)
	a.replaceCurrent()
	settle(tt, 3)
	if a.Text != "x1 y2 x3" {
		t.Fatalf("replace one: %q", a.Text)
	}
	if a.ws.find.cur != 1 { // the third x is now the second match
		t.Fatalf("cur = %d, want 1", a.ws.find.cur)
	}
}

func TestJumpKeepsTextListGutterAndTicksTogether(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "line %d %s\n", i, map[bool]string{true: "needle", false: "hay"}[i%7 == 0])
	}
	a, tt := newApp(t, b.String())
	a.setTab(1)
	a.find.opts.Find, a.find.opts.Replace = "needle", "N"
	a.find.opts.MatchCase = true
	settle(tt, 3)
	a.jumpTo(2)
	settle(tt, 3)
	f := &a.ws.find
	pv, _ := a.shownPreview()
	if f.cur != 2 || pv == nil {
		t.Fatalf("cur %d pv %v", f.cur, pv)
	}
	line := pv.curLine
	if line != 14 {
		t.Fatalf("current line %d, want 14", line)
	}
	st := a.ws.pvEd.st
	gotRow := false
	for _, gl := range st.Gutter.Lines {
		if gl.Line == line && gl.NumberFill.A > 0 {
			gotRow = true
		}
	}
	if !gotRow {
		t.Error("gutter row of the current match not highlighted")
	}
	outlined := 0
	for _, h := range st.Highlights {
		if h.Outline.A > 0 {
			outlined++
		}
	}
	if outlined != 2 { // the struck match and its replacement
		t.Errorf("outlined spans = %d", outlined)
	}
	if !tt.HasText("第 3 / 6 处 · 第 15 行") {
		t.Errorf("status: %q", tt.Texts())
	}
	// ⌘G / ⇧⌘G step through and wrap.
	tt.Key(ui.Cmd, ui.KeyG)
	settle(tt, 2)
	if f.cur != 3 {
		t.Errorf("⌘G: %d", f.cur)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	settle(tt, 2)
	if f.cur != 1 {
		t.Errorf("⇧⌘G: %d", f.cur)
	}
}

func TestPatternMenuApplyAndRestore(t *testing.T) {
	a, tt := newApp(t, "价格 5元 和 12元")
	a.setTab(1)
	a.find.opts.Find, a.find.opts.Replace = "5", "六"
	settle(tt, 2)
	p, ok := a.patternNamed("价格")
	if !ok {
		t.Fatal("no 价格 pattern")
	}
	a.applyPattern(p)
	settle(tt, 2)
	if a.find.opts.Find != `(\d+)元` || a.find.opts.Replace != "¥$1" || a.find.modeIdx != 1 || a.ws.find.pat.applied != "价格" {
		t.Fatalf("applied: %+v %+v", a.find.opts, a.ws.find.pat)
	}
	// A second pick takes it off and restores what was there.
	a.applyPattern(p)
	if a.find.opts.Find != "5" || a.find.opts.Replace != "六" || a.find.modeIdx != 0 || a.ws.find.pat.applied != "" {
		t.Fatalf("restored: %+v", a.find.opts)
	}
	// So does the × on the tag.
	a.applyPattern(p)
	settle(tt, 2)
	if err := tt.Click("取消这个模式，恢复原来的规则"); err != nil {
		t.Fatal(err)
	}
	if a.find.opts.Find != "5" || a.ws.find.pat.applied != "" {
		t.Fatalf("× restore: %+v", a.find.opts)
	}
	// Editing the find box by hand drops the tag.
	a.applyPattern(p)
	settle(tt, 2)
	a.find.opts.Find = "abc"
	settle(tt, 2)
	if a.ws.find.pat.applied != "" {
		t.Fatal("tag stayed after a hand edit")
	}
}

func TestPatternMenuHoverPreviewsMatches(t *testing.T) {
	a, tt := newApp(t, "tel 13812345678 and 13987654321")
	a.setTab(1)
	a.togglePatternMenu()
	settle(tt, 3)
	if !tt.HasText("悬停预览 · 点击使用 · 再点取消") {
		t.Fatalf("menu not open: %q", tt.Texts())
	}
	moveTo(t, tt, "中国大陆手机号")
	if a.ws.find.pat.hover != "中国大陆手机号" {
		t.Fatalf("hover = %q", a.ws.find.pat.hover)
	}
	pv, _ := a.shownPreview()
	if pv == nil || !pv.hitMode || !tt.HasText("模式「中国大陆手机号」") || !tt.HasText("2 处匹配") {
		t.Fatalf("pattern preview: %v %q", pv, tt.Texts())
	}
}

func TestRegexErrorDisablesReplace(t *testing.T) {
	a, tt := newApp(t, "abc")
	a.setTab(1)
	a.find.modeIdx = 1
	a.find.opts.Find = "(ab"
	settle(tt, 3)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "正则写法有误") {
		t.Fatalf("no error box: %q", tt.Texts())
	}
	a.find.opts.Replace = "x"
	a.replaceAllIncluded()
	if a.Text != "abc" {
		t.Fatalf("replaced despite the error: %q", a.Text)
	}
	if shake(0.2) != -5 || shake(0.4) != 5 || shake(0.6) != -3 || shake(0.8) != 2 || shake(1) != 0 {
		t.Error("shake keyframes")
	}
}

func TestGutterClickPicksWholeLines(t *testing.T) {
	a, tt := newApp(t, "one\ntwo\nthree")
	settle(tt, 2)
	a.gutterClick(1)
	if !a.ws.selLines[1] || a.Scope() != "选区" || a.ed.Buffer.Slice(a.selections()[0].Start(), a.selections()[0].End()) != "two\n" {
		t.Fatalf("pick: %v %q", a.ws.selLines, a.scopeText())
	}
	a.gutterClick(1)
	if len(a.ws.selLines) != 0 || a.Scope() != "全文" {
		t.Fatalf("unpick: %v", a.ws.selLines)
	}
	a.gutterClick(0)
	a.Text = "changed"
	settle(tt, 2)
	if len(a.ws.selLines) != 0 {
		t.Fatal("picked lines survived a text change")
	}
}

func TestReduceMotionFinishesAnimationsAtOnce(t *testing.T) {
	a, tt := newApp(t, "a   b")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt, 2)
	a.applyAction("Remove Extra Spaces")
	settle(tt, 2)
	if a.ws.applyFx != nil {
		t.Fatal("apply animation should be skipped")
	}
}

func TestLargeTextPreviewIsCached(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "row %d  with   spaces   and 价格 %d元\n", i, i)
	}
	a, tt := newApp(t, b.String())
	settle(tt, 2)
	start := time.Now()
	r := a.actionResult("Remove Extra Spaces")
	pv := r.preview("Remove Extra Spaces")
	first := time.Since(start)
	if pv == nil || !r.changed() {
		t.Fatal("no preview")
	}
	start = time.Now()
	for i := 0; i < 100; i++ {
		_ = a.actionResult("Remove Extra Spaces").preview("Remove Extra Spaces")
	}
	if again := time.Since(start); again > first/2+5*time.Millisecond {
		t.Errorf("repeat lookups are not cached: first %v, 100 more %v", first, again)
	}
	// Many matches: the list renders at most 300 rows.
	a.setTab(1)
	a.find.modeIdx = 1
	a.find.opts.Find, a.find.opts.Replace = `\d+元`, "¥"
	start = time.Now()
	settle(tt, 3)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("frames with 3000 matches took %v", d)
	}
	if !tt.HasText("3000 / 3000") && !tt.HasText("1 / 3000") {
		t.Errorf("counter: %q", tt.Texts()[:20])
	}
}

func TestSavedPatternPersists(t *testing.T) {
	a, tt := newApp(t, "x")
	a.setTab(1)
	a.find.modeIdx = 1
	a.find.opts.Find, a.find.opts.Replace = `(\d+)号`, "No.$1"
	settle(tt, 2)
	a.saveCurrentPattern()
	_, mine := a.patternItems()
	if len(mine) != 1 || mine[0].pattern != `(\d+)号` {
		t.Fatalf("mine: %+v", mine)
	}
}

func TestHotRowFollowsThePointerUpAndOff(t *testing.T) {
	a, tt := newApp(t, "a   b\n\nc")
	settle(tt, 2)
	last := a.cleanSections()[1].rows
	lastRow := last[len(last)-1]
	first := a.cleanSections()[0].rows[0]
	moveTo(t, tt, lastRow.name)
	if a.ws.hov != lastRow.id {
		t.Fatalf("hover = %q, want the last row", a.ws.hov)
	}
	// Moving up to a row above must take the highlight with it.
	moveTo(t, tt, first.name)
	if a.ws.hov != first.id {
		t.Fatalf("hover stayed at %q after moving up to %q", a.ws.hov, first.id)
	}
	// A section heading is not a row: the text is put back.
	moveTo(t, tt, "动作链")
	if a.ws.hov != "" {
		t.Fatalf("hover = %q on a heading", a.ws.hov)
	}
}

func TestAppIconChoicePersistsAndDefaultsToTheSecond(t *testing.T) {
	a, tt := newApp(t, "x")
	if got := a.currentAppIcon(); got != "mint-minimal" || AppIcons[1].ID != got {
		t.Fatalf("default icon %q", got)
	}
	var set []byte
	a.Platform = iconRecorder{NopPlatform{}, &set}
	a.OpenTool(PageSettings)
	settle(tt, 2)
	if !tt.HasText("Cosmic Flow") {
		t.Fatalf("icon tiles missing: %q", tt.Texts())
	}
	a.chooseAppIcon("cosmic-flow") // what clicking the tile does
	if len(set) == 0 || string(set) != string(AppIconPNG("cosmic-flow")) {
		t.Fatal("the Dock icon was not changed")
	}
	if SavedAppIcon(a.Lib.Path()) != "cosmic-flow" {
		t.Fatalf("not remembered: %q", SavedAppIcon(a.Lib.Path()))
	}
	if SavedAppIcon("/nonexistent/library.json") != DefaultAppIcon {
		t.Fatal("unsaved choice should be the default")
	}
	for _, ic := range AppIcons {
		if len(AppIconPNG(ic.ID)) < 1000 {
			t.Errorf("icon %s missing", ic.ID)
		}
	}
}

type iconRecorder struct {
	NopPlatform
	got *[]byte
}

func (r iconRecorder) SetAppIcon(png []byte) { *r.got = png }

func TestToolsMenuIsDrawnInTheApp(t *testing.T) {
	a, tt := newApp(t, "x")
	settle(tt, 2)
	if err := tt.Click("工具"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !tt.HasText("批量替换…") || !tt.HasText("粘贴覆盖（用剪贴板替换全部文本）") {
		t.Fatalf("menu rows: %q", tt.Texts())
	}
	if err := tt.Click("批量替换…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if a.Page != PageBatch {
		t.Fatalf("page %q", a.Page)
	}
	if *a.menuFlag("tools") {
		t.Fatal("menu stayed open after choosing")
	}
}

func TestNewCleanerButtonOpensChainEditor(t *testing.T) {
	a, tt := newApp(t, "x")
	settle(tt, 2)
	n := len(a.Lib.Chains)
	if err := tt.Click("新建清理器"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if a.Page != PageChains || len(a.Lib.Chains) != n+1 || a.chains.selID != a.Lib.Chains[n].ID || len(a.Lib.Chains[n].Steps) != 0 {
		t.Fatalf("page %q chains %d", a.Page, len(a.Lib.Chains))
	}
}

func TestFileOpenedBySystemStaysOpenThroughActivation(t *testing.T) {
	a, tt := newApp(t, "clip")
	settle(tt, 2)
	p := filepath.Join(t.TempDir(), "dropped.txt")
	if err := os.WriteFile(p, []byte("from the dock"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.OpenPath(p)
	// The activation that follows a Dock drop reads the clipboard: it must
	// not pull the window back to the clipboard tab.
	a.LoadClipboard("new clipboard text")
	if a.cur != 1 || a.Text != "from the dock" {
		t.Fatalf("cur=%d text=%q", a.cur, a.Text)
	}
	a.openedAt = time.Now().Add(-time.Minute)
	a.LoadClipboard("new clipboard text")
	if a.cur != 0 {
		t.Fatalf("a later activation should show the clipboard again, cur=%d", a.cur)
	}
}

type windowRecorder struct {
	NopPlatform
	name, path, text, saved *string
}

func (r windowRecorder) OpenWindow(name, path, text, saved string) {
	if r.name != nil {
		*r.name = name
	}
	if r.path != nil {
		*r.path = path
	}
	if r.text != nil {
		*r.text = text
	}
	if r.saved != nil {
		*r.saved = saved
	}
}

type closeRecorder struct {
	NopPlatform
	closes int
}

func (r *closeRecorder) CloseWindow() { r.closes++ }

func TestTearingOffATabOpensAWindow(t *testing.T) {
	a, tt := newApp(t, "clip")
	var name, path, text, saved string
	a.Platform = windowRecorder{name: &name, path: &path, text: &text, saved: &saved}
	p := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(p, []byte("file body"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.loadFile(p)
	settle(tt, 2)
	a.ed.Buffer.Edit(editor.Edit{Start: 9, End: 9, Text: "!"}) // an unsaved edit travels with it
	// The 剪贴板 tab opens a copy, with no file, and stays.
	a.switchDoc(0)
	a.detachDoc(0)
	if name != clipCopyName || path != "" || text != "clip" || len(a.docs) != 2 || a.cur != 0 {
		t.Fatalf("clipboard copy %q %q %q docs=%d", name, path, text, len(a.docs))
	}
	a.switchDoc(1)
	a.detachDoc(1)
	settle(tt, 2)
	if name != "notes.txt" || path != p || text != "file body!" || saved != "file body" {
		t.Fatalf("window for %q %q %q saved %q", name, path, text, saved)
	}
	if len(a.docs) != 1 || a.cur != 0 || a.Text != "clip" {
		t.Fatalf("main window kept docs=%d cur=%d %q", len(a.docs), a.cur, a.Text)
	}
}

func TestDetachedWindowHoldsOneFile(t *testing.T) {
	lib := engine.LoadLibrary(filepath.Join(t.TempDir(), "library.json"))
	a := NewDetached(lib, nil, "notes.txt", "/x/notes.txt", "hello", "hello")
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt, 3)
	if !tt.HasText("notes.txt") || tt.HasText("复制并完成") || a.Text != "hello" {
		t.Fatalf("detached window: %q", tt.Texts())
	}
	before := lib.Settings.View
	a.view.zoom = 1.5
	settle(tt, 2)
	if lib.Settings.View != before {
		t.Fatal("a detached window must not rewrite the saved view options")
	}
}

func TestDraggingATabDownTearsItOff(t *testing.T) {
	a, tt := newApp(t, "clip")
	var name, path, text string
	a.Platform = windowRecorder{name: &name, path: &path, text: &text}
	p := filepath.Join(t.TempDir(), "drag.txt")
	if err := os.WriteFile(p, []byte("body"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.loadFile(p)
	settle(tt, 3)
	r, ok := tt.Find("drag.txt")
	if !ok {
		t.Fatalf("no tab: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	for dy := float32(10); dy <= 90; dy += 20 {
		tt.Move(x, y+dy)
		settle(tt, 1)
	}
	tt.Release(x, y+90)
	settle(tt, 3)
	if name != "drag.txt" || path != p || len(a.docs) != 1 {
		t.Fatalf("drag did not tear the tab off: %q docs=%d", name, len(a.docs))
	}
}

func TestDraggingTheClipboardTitleOpensACopy(t *testing.T) {
	a, tt := newApp(t, "clip text")
	var name, path, text string
	a.Platform = windowRecorder{name: &name, path: &path, text: &text}
	settle(tt, 3)
	r, ok := tt.Find("剪贴板")
	if !ok {
		t.Fatalf("no title: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	for dy := float32(10); dy <= 90; dy += 20 {
		tt.Move(x, y+dy)
		settle(tt, 1)
	}
	tt.Release(x, y+90)
	settle(tt, 3)
	if name != clipCopyName || path != "" || text != "clip text" {
		t.Fatalf("drag opened %q %q %q", name, path, text)
	}
	if len(a.docs) != 1 || a.cur != 0 || a.Text != "clip text" {
		t.Fatalf("the 剪贴板 must stay: docs=%d cur=%d %q", len(a.docs), a.cur, a.Text)
	}
}

func TestShortDragOfATabIsNoTearOff(t *testing.T) {
	a, tt := newApp(t, "clip")
	var name, path, text string
	a.Platform = windowRecorder{name: &name, path: &path, text: &text}
	p := filepath.Join(t.TempDir(), "wobble.txt")
	if err := os.WriteFile(p, []byte("body"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.loadFile(p)
	settle(tt, 3)
	r, _ := tt.Find("wobble.txt")
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x, y+8)
	settle(tt, 2)
	tt.Release(x, y+8)
	settle(tt, 3)
	if name != "" || len(a.docs) != 2 {
		t.Fatal("a short drag tore the tab off")
	}
}

func TestEditMenuUndoWorksWhateverHasTheFocus(t *testing.T) {
	a, tt := newApp(t, "a   b")
	settle(tt, 2)
	// Click a cleaner row: the focus is now on a button, not the text.
	id := rowID(t, a, "删除多余空格")
	_ = id
	if err := tt.Click("删除多余空格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if a.Text != "a b" {
		t.Fatalf("applied: %q", a.Text)
	}
	tt.Command("undo") // what ⌘Z sends from the Edit menu on macOS
	settle(tt, 2)
	if a.Text != "a   b" {
		t.Fatalf("⌘Z from the menu did nothing: %q", a.Text)
	}
	tt.Command("redo")
	settle(tt, 2)
	if a.Text != "a b" {
		t.Fatalf("redo from the menu: %q", a.Text)
	}
}

type dialogCounter struct {
	NopPlatform
	saves *int
}

func (d dialogCounter) SaveFile(string, string) string { *d.saves++; return "" }

func TestCmdSWritesTheFileWithoutAsking(t *testing.T) {
	a, tt := newApp(t, "clip")
	var dialogs int
	a.Platform = dialogCounter{NopPlatform{}, &dialogs}
	p := filepath.Join(t.TempDir(), "doc.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.loadFile(p)
	settle(tt, 2)
	a.ed.Buffer.Edit(editor.Edit{Start: 3, End: 3, Text: " and new"})
	tt.Key(ui.Cmd, ui.KeyS)
	settle(tt, 2)
	got, _ := os.ReadFile(p)
	if string(got) != "old and new" || dialogs != 0 {
		t.Fatalf("file %q, dialogs %d", got, dialogs)
	}
	// 存储为… and a document without a file still ask.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	time.Sleep(50 * time.Millisecond)
	if dialogs != 1 {
		t.Fatalf("save as did not ask: %d", dialogs)
	}
	a.switchDoc(0)
	tt.Key(ui.Cmd, ui.KeyS)
	time.Sleep(50 * time.Millisecond)
	if dialogs != 2 {
		t.Fatalf("the clipboard has no file and must ask: %d", dialogs)
	}
}

func TestActivationKeepsTheFileYouAreOn(t *testing.T) {
	a, tt := newApp(t, "")
	a.LoadClipboard("clip")
	p := filepath.Join(t.TempDir(), "b.txt")
	if err := os.WriteFile(p, []byte("file b"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.loadFile(p)
	a.openedAt = time.Now().Add(-time.Minute)
	settle(tt, 2)
	// A Dock click with the clipboard unchanged stays on the file.
	if a.ActivateClipboard("clip"); a.cur != 1 || a.Text != "file b" {
		t.Fatalf("jumped away: cur=%d %q", a.cur, a.Text)
	}
	// New text on the clipboard never replaces a non-empty 剪贴板 document in
	// the background; it offers the pill instead, and the file stays in front.
	a.ed.Select(3, 5)
	if a.ActivateClipboard("something new") || a.cur != 1 || a.Text != "file b" {
		t.Fatalf("new clipboard: cur=%d %q", a.cur, a.Text)
	}
	if s := a.ed.Selection(); s.Anchor != 3 || s.Head != 5 {
		t.Fatalf("the file's selection moved: %+v", s)
	}
	if d := a.docs[0]; d.text != "clip" || !a.clipHasPending || a.clipPending != "something new" {
		t.Fatalf("non-empty 剪贴板 replaced: %q pending=%v/%q", d.text, a.clipHasPending, a.clipPending)
	}
	// An empty 剪贴板 document still fills quietly in the background.
	a.onClipDoc(func() { a.replaceAll("") })
	if !a.ActivateClipboard("fresh fill") || a.cur != 1 || a.Text != "file b" {
		t.Fatalf("empty 剪贴板 fill: cur=%d %q", a.cur, a.Text)
	}
	if d := a.docs[0]; d.text != "fresh fill" || a.clipHasPending {
		t.Fatalf("剪贴板 document: %q pending=%v", d.text, a.clipHasPending)
	}
	// Edited since it was loaded: kept as is, and the pill offers the new
	// clipboard; still no jump.
	a.switchDoc(0)
	a.replaceAll("something new, edited")
	a.switchDoc(1)
	if a.ActivateClipboard("third copy") || a.cur != 1 {
		t.Fatalf("edited 剪贴板: cur=%d", a.cur)
	}
	if d := a.docs[0]; d.text != "something new, edited" || !a.clipHasPending || a.clipPending != "third copy" {
		t.Fatalf("edited 剪贴板 replaced: %q pending=%v", d.text, a.clipHasPending)
	}
	// The menu bar icon and the shortcut ask for the clipboard on purpose,
	// switching to it and offering the pill without overwriting it.
	if a.LoadClipboard("third copy"); a.cur != 0 || a.Text != "something new, edited" || !a.clipHasPending {
		t.Fatalf("explicit open: cur=%d text=%q pending=%v", a.cur, a.Text, a.clipHasPending)
	}
}

func TestTextStaysEditableWhileFindHasMatches(t *testing.T) {
	a, tt := newApp(t, "alpha beta alpha")
	a.setTab(1)
	a.find.opts.Find, a.find.opts.Replace = "alpha", "A"
	settle(tt, 3)
	if pv, _ := a.shownPreview(); pv == nil {
		t.Fatal("no preview while searching")
	}
	// Clicking into the preview hands the click to the text itself, where
	// the caret lands at the same place.
	pv, _ := a.shownPreview()
	r, ok := tt.Find("剪贴板文本")
	if !ok {
		t.Fatalf("no editor: %q", tt.Texts())
	}
	tt.ClickAt(r.X+90, r.Y+12)
	merged := a.ws.pvEd.st.Selection().Head
	want := pv.origOffset(merged)
	settle(tt, 3)
	if !a.ws.editing {
		t.Fatal("clicking into the preview did not switch to the editable text")
	}
	if s := a.ed.Selection(); s.Head != want {
		t.Fatalf("caret at %d, want %d", s.Head, want)
	}
	if !tt.Focused("剪贴板文本") {
		t.Fatalf("the text does not have the focus")
	}
	tt.Type("X")
	settle(tt, 2)
	if len(a.Text) != len("alpha beta alpha")+1 || !strings.Contains(a.Text, "X") {
		t.Fatalf("typed: %q", a.Text)
	}
	// Matches stay marked in the editable text, and using the find box
	// brings the preview back.
	n := 0
	for _, h := range a.ed.Highlights {
		if h.Underline.A > 0 {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("matches marked while editing: %d", n)
	}
	a.jumpTo(1)
	settle(tt, 2)
	if a.ws.editing {
		t.Fatal("jumping should show the preview again")
	}
}

func openNotes(t *testing.T, a *App, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a.loadFile(p)
	return p
}

func TestCmdWClosesTheFileTabNotTheWindow(t *testing.T) {
	a, tt := newApp(t, "clip")
	rec := &closeRecorder{}
	a.Platform = rec
	openNotes(t, a, "file body")
	settle(tt, 2)
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if rec.closes != 0 {
		t.Fatal("⌘W closed the window")
	}
	if tt.HasText("未存储的更改") {
		t.Fatal("a clean file asked")
	}
	if len(a.docs) != 1 || a.cur != 0 || a.Text != "clip" {
		t.Fatalf("docs %d cur %d %q", len(a.docs), a.cur, a.Text)
	}
}

func TestCmdWAsksBeforeDroppingUnsavedEdits(t *testing.T) {
	a, tt := newApp(t, "clip")
	rec := &closeRecorder{}
	a.Platform = rec
	p := openNotes(t, a, "file body")
	settle(tt, 2)
	a.ed.Buffer.Edit(editor.Edit{Start: 9, End: 9, Text: "!"})
	a.syncEditor()
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if rec.closes != 0 || len(a.docs) != 2 || !tt.HasText("关闭这个标签前要存储吗") {
		t.Fatalf("closes %d docs %d texts %q", rec.closes, len(a.docs), tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if len(a.docs) != 2 || a.Text != "file body!" || tt.HasText("关闭这个标签前要存储吗") {
		t.Fatalf("cancel: docs %d %q prompt %v", len(a.docs), a.Text, tt.HasText("关闭这个标签前要存储吗"))
	}
	// Escape cancels too.
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
	if len(a.docs) != 2 || a.Text != "file body!" {
		t.Fatalf("escape: docs %d %q", len(a.docs), a.Text)
	}
	// Don't save drops the tab and leaves the file alone.
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if err := tt.Click("不存储"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "file body" || len(a.docs) != 1 || a.Text != "clip" || rec.closes != 0 {
		t.Fatalf("discard: file %q docs %d %q closes %d", got, len(a.docs), a.Text, rec.closes)
	}
}

func TestCmdWSavesThenClosesTheTab(t *testing.T) {
	a, tt := newApp(t, "clip")
	rec := &closeRecorder{}
	a.Platform = rec
	p := openNotes(t, a, "file body")
	settle(tt, 2)
	a.ed.Buffer.Edit(editor.Edit{Start: 9, End: 9, Text: "!"})
	a.syncEditor()
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if err := tt.Click("存储"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "file body!" || len(a.docs) != 1 || a.cur != 0 || rec.closes != 0 {
		t.Fatalf("save: file %q docs %d cur %d closes %d", got, len(a.docs), a.cur, rec.closes)
	}
}

func TestCmdSThenCmdWClosesWithoutAsking(t *testing.T) {
	a, tt := newApp(t, "clip")
	a.Platform = &closeRecorder{}
	p := openNotes(t, a, "old")
	settle(tt, 2)
	a.ed.Buffer.Edit(editor.Edit{Start: 3, End: 3, Text: " and new"})
	a.syncEditor()
	tt.Key(ui.Cmd, ui.KeyS)
	settle(tt, 2)
	got, err := os.ReadFile(p)
	if err != nil || string(got) != "old and new" {
		t.Fatalf("saved %q err %v", got, err)
	}
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if tt.HasText("关闭这个标签前要存储吗") || len(a.docs) != 1 {
		t.Fatalf("asked after save: docs %d", len(a.docs))
	}
}

func TestCmdWOnTheClipboardHidesTheWindow(t *testing.T) {
	a, tt := newApp(t, "clip")
	rec := &closeRecorder{}
	a.Platform = rec
	settle(tt, 2)
	a.Text = "edited and not copied"
	a.syncEditor()
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if rec.closes != 1 || tt.HasText("关闭这个标签前要存储吗") || a.Text != "edited and not copied" {
		t.Fatalf("closes %d text %q", rec.closes, a.Text)
	}
	// A file tab stays open: ⌘W on the 剪贴板 hides the window, it does not
	// throw the file away.
	openNotes(t, a, "keep me")
	a.switchDoc(0)
	settle(tt, 2)
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if rec.closes != 2 || len(a.docs) != 2 || a.docs[1].text != "keep me" {
		t.Fatalf("closes %d docs %d", rec.closes, len(a.docs))
	}
}

func TestTabCloseButtonAsksToo(t *testing.T) {
	a, tt := newApp(t, "clip")
	a.Platform = &closeRecorder{}
	openNotes(t, a, "file body")
	settle(tt, 2)
	a.ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "x"})
	a.syncEditor()
	settle(tt, 2)
	if err := tt.Click("关闭 notes.txt"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("关闭这个标签前要存储吗") || len(a.docs) != 2 {
		t.Fatalf("docs %d texts %q", len(a.docs), tt.Texts())
	}
	if err := tt.Click("不存储"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if len(a.docs) != 1 || a.Text != "clip" {
		t.Fatalf("docs %d %q", len(a.docs), a.Text)
	}
}

func TestDetachedCmdWAsksThenClosesTheWindow(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := engine.LoadLibrary(filepath.Join(dir, "library.json"))
	rec := &closeRecorder{}
	a := NewDetached(lib, rec, "notes.txt", p, "hello!", "hello")
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt, 2)
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if rec.closes != 0 || !tt.HasText("关闭这个标签前要存储吗") {
		t.Fatalf("closes %d prompt %v", rec.closes, tt.HasText("关闭这个标签前要存储吗"))
	}
	tt.Key(0, ui.KeyEnter) // 存储 is the default button
	settle(tt, 2)
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello!" || rec.closes != 1 {
		t.Fatalf("file %q closes %d", got, rec.closes)
	}
}

func TestCleanDetachedTabClosesTheWindow(t *testing.T) {
	lib := engine.LoadLibrary(filepath.Join(t.TempDir(), "library.json"))
	rec := &closeRecorder{}
	a := NewDetached(lib, rec, "notes.txt", "/x/notes.txt", "hello", "hello")
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt, 2)
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt, 2)
	if rec.closes != 1 || tt.HasText("关闭这个标签前要存储吗") {
		t.Fatalf("closes %d", rec.closes)
	}
}

func TestClosingAnEditedClipboardCopyAsks(t *testing.T) {
	lib := engine.LoadLibrary(filepath.Join(t.TempDir(), "library.json"))
	rec := &closeRecorder{}
	a := NewDetached(lib, rec, clipCopyName, "", "copy", "copy")
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt, 2)
	if a.docDirty(0) {
		t.Fatal("an untouched copy is not dirty")
	}
	a.ed.Buffer.Edit(editor.Edit{Start: 4, End: 4, Text: "!"})
	a.CloseCurrentTab()
	if !a.closeAsk || rec.closes != 0 {
		t.Fatalf("an edited copy closed without asking: ask=%v closes=%d", a.closeAsk, rec.closes)
	}
}

func TestTitleBarCrumbsDoNotOverlapControls(t *testing.T) {
	for _, w := range []int{1200, 1024, 900} {
		t.Run(fmt.Sprint("w=", w), func(t *testing.T) {
			lib := engine.LoadLibrary(filepath.Join(t.TempDir(), "library.json"))
			a := New(lib, nil)
			a.LoadClipboard("hello  world\n\nfoo")
			tt := ui.NewTester(a.View, w, 700)
			tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 78})
			settle(tt, 2)

			a.clipAt = time.Now().Add(-time.Hour)
			a.applyAction("Remove Extra Spaces")
			a.pushStep("编辑", nil)
			a.applyAction("Uppercase")
			a.pushStep("新动作链 1", &engine.Step{Kind: engine.KindCleaner, Cleaner: "Uppercase"})
			a.pushStep("编辑", nil)
			a.pushStep("新动作链 1", &engine.Step{Kind: engine.KindCleaner, Cleaner: "Trim Lines"})
			a.pushStep("载入新剪贴板", nil)
			a.pushStep("替换「Ny」", &engine.Step{Kind: engine.KindFind})
			a.clipHasPending = true
			a.clipPending = "newer clip"
			settle(tt, 4)

			mustFind := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q in %q", label, tt.Texts())
				}
				if r.X < 0 || r.X+r.W > float32(w)+0.5 {
					t.Fatalf("%q out of window [0, %d]: %+v", label, w, r)
				}
				return r
			}
			clipR := mustFind("剪贴板")
			openR := mustFind("打开文件")
			saveR := mustFind("存为动作链")
			pendR := mustFind("剪贴板有新内容 · 载入")
			toolR := mustFind("工具")
			undoR := mustFind("撤销")
			redoR := mustFind("重做")
			doneR := mustFind("复制并完成")

			ordered := []struct {
				name string
				r    ui.Rect
			}{
				{"剪贴板", clipR},
				{"打开文件", openR},
				{"存为动作链", saveR},
				{"剪贴板有新内容 · 载入", pendR},
				{"工具", toolR},
				{"撤销", undoR},
				{"重做", redoR},
				{"复制并完成", doneR},
			}
			for i := 1; i < len(ordered); i++ {
				prev, cur := ordered[i-1], ordered[i]
				if prev.r.X+prev.r.W > cur.r.X+0.5 {
					t.Fatalf("%s (%+v) overlaps %s (%+v)", prev.name, prev.r, cur.name, cur.r)
				}
			}

			// The active step must stay visible when width allows crumbs, and never cross into saveR.
			if curR, ok := tt.Find("替换「Ny」"); ok {
				if curR.X < openR.X+openR.W-0.5 {
					t.Fatalf("current crumb %+v overlaps open button %+v", curR, openR)
				}
				if curR.X+curR.W > saveR.X+0.5 {
					t.Fatalf("current crumb %+v overlaps savechain %+v", curR, saveR)
				}
			}
		})
	}
}

func TestTitleBarManyTabsDoNotOverflow(t *testing.T) {
	for _, w := range []int{1180, 820} {
		t.Run(fmt.Sprint("w=", w), func(t *testing.T) {
			lib := engine.LoadLibrary(filepath.Join(t.TempDir(), "library.json"))
			a := New(lib, nil)
			a.Text = "clip"
			tt := ui.NewTester(a.View, w, 700)
			tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 78})
			dir := t.TempDir()
			for i := 0; i < 6; i++ {
				p := filepath.Join(dir, fmt.Sprintf("long-document-file-name-%d.txt", i))
				if err := os.WriteFile(p, []byte("body"), 0o644); err != nil {
					t.Fatal(err)
				}
				a.loadFile(p)
			}
			settle(tt, 3)
			for _, label := range []string{"打开文件", "工具", "撤销", "重做"} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				if r.X+r.W > float32(w)+0.5 {
					t.Fatalf("%q overflowed window %d: %+v", label, w, r)
				}
			}
		})
	}
}

func TestCmdFSeedsFindFromSelection(t *testing.T) {
	text := "第一行 关键词(1) 示例\n第二行 关键词(1) 再次出现\n第三行 其他文字"
	a, tt := newApp(t, text)
	a.find.modeIdx = 1 // regex mode beforehand; literal keyword selection should still match cleanly
	settle(tt, 2)

	// Select the second occurrence of "关键词(1)" while on the 清理 tab.
	second := strings.LastIndex(text, "关键词(1)")
	a.ed.Select(second, second+len("关键词(1)"))
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt, 2)

	if a.ws.tab != 1 {
		t.Fatalf("tab = %d, want 1", a.ws.tab)
	}
	if a.find.opts.Find != "关键词(1)" {
		t.Fatalf("find box = %q, want %q", a.find.opts.Find, "关键词(1)")
	}
	if a.find.modeIdx != 0 {
		t.Fatalf("modeIdx = %d, want 0 (literal)", a.find.modeIdx)
	}
	if a.ws.find.scoped {
		t.Fatal("single-line keyword Cmd+F should search whole document, not only selection")
	}
	if a.ws.find.cur != 1 {
		t.Fatalf("cur = %d, want 1 (selected occurrence)", a.ws.find.cur)
	}
	if !tt.HasText("第 2 / 2 处 · 第 2 行") {
		t.Fatalf("status missing 2/2: %q", tt.Texts())
	}
	if !tt.Focused("查找") {
		t.Fatal("find input not focused")
	}

	// While focus stays in the find box, typing replaces the seeded keyword and
	// pressing Cmd+F again must not overwrite it with the editor's inactive selection.
	tt.Type("其他")
	settle(tt, 2)
	if a.find.opts.Find != "其他" {
		t.Fatalf("typed query = %q, want %q", a.find.opts.Find, "其他")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt, 2)
	if a.find.opts.Find != "其他" {
		t.Fatalf("Cmd+F inside find box overwrote query to %q", a.find.opts.Find)
	}

	// Clicking back into the workspace text to select a new keyword and pressing
	// Cmd+F updates the find box and shows the matches preview again.
	if err := tt.Click("剪贴板文本"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	start := strings.Index(text, "示例")
	a.ed.Select(start, start+len("示例"))
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt, 2)
	if a.find.opts.Find != "示例" || a.ws.editing {
		t.Fatalf("after reselecting in workspace: find=%q editing=%v", a.find.opts.Find, a.ws.editing)
	}
}

func TestCmdFMultilineKeepsSelectionScope(t *testing.T) {
	text := "alpha one\nalpha two\nalpha three"
	a, tt := newApp(t, text)
	a.find.opts.Find = "alpha"
	settle(tt, 2)

	end := strings.Index(text, "\nalpha three")
	a.ed.Select(0, end)
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt, 2)

	if a.find.opts.Find != "alpha" {
		t.Fatalf("multiline selection overwrote find box: %q", a.find.opts.Find)
	}
	if !a.ws.find.scoped || !tt.HasText("仅选区 ×") || !tt.HasText("2 处") {
		t.Fatalf("multiline Cmd+F should scope to selection: scoped=%v texts=%q", a.ws.find.scoped, tt.Texts())
	}
}
