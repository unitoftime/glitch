package ui

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/unitoftime/flow/glm"
	"github.com/unitoftime/glitch"
)

// --------------------------------------------------------------------------------
// - Text Input
// --------------------------------------------------------------------------------
// A text box, of one line or of several (see TextInputConfig.Lines). It has the keyboard from a click on it until a click anywhere else (see focusOnClick), and while it does:
// - Typing, pasting, Backspace and Delete replace the selection, if there is one
// - Arrows, Home and End move the cursor. Ctrl (or Alt, ie Option on macOS) moves by word, and Super (Cmd on macOS) with an arrow goes to the start or end of the row. Ctrl with Home or End, or Super with Up or Down, goes to the start or end of the text. Shift extends the selection
// - With several lines, the text wraps at spaces, Enter starts a new line, Up and Down move between rows, and the rows scroll to keep the cursor in view
// - Ctrl (or Cmd) with A selects all, C copies, X cuts, V pastes, Z undoes, and Y or Shift+Z redoes
// - Clicking puts the cursor where it lands, dragging selects, shift-clicking extends the selection, and a double click selects a word
// Note: Cmd counts as Ctrl, and Option as the word key, everywhere, rather than only on macOS. So the browser build gets them on a Mac too, where it can't tell what it runs on. On the other systems those keys are mostly taken by the system anyway

// The options of a text input, see TextInputExt
type TextInputConfig struct {
	Placeholder string // Drawn dim while the text is empty, with the cursor at its start
	MaxLen      int    // The most bytes that the text can have, ie to match a limit that a server checks. 0 is no limit
	Lines       int    // The rows that are shown. More than 1 makes a box that wraps its text and takes newlines. 0 is 1
}

func TextInput(label string, str *string, rect glitch.Rect, style Style) {
	TextInputExt(label, str, rect, style, TextInputConfig{})
}

func TextInputExt(label string, str *string, rect glitch.Rect, style Style, config TextInputConfig) {
	textInputId(getId(label), str, rect, style, config, gStyle.TextCursor.Normal, 2.0)
}

// Replaces the bytes from start to end of the text that the focused input edits with insert, as one step that undo takes back, and puts the cursor after it. Returns false and changes nothing if the result would be longer than maxLen (0 is no limit)
// Note: For an edit that comes from outside the input, ie a completion. All or nothing, so that a completion never goes in cut short
func ReplaceInputText(str *string, start, end int, insert string, maxLen int) bool {
	if maxLen > 0 && len(*str)-(end-start)+len(insert) > maxLen {
		return false
	}

	e := &global.edit
	e.anchor, e.cursor = start, end
	*str = e.replaceSelection(*str, insert, 0, editOther)
	return true
}

const (
	maxUndoSteps      = 100
	doubleClickTime   = 400 * time.Millisecond
	cursorBlinkPeriod = 1060 * time.Millisecond // One on and off. The cursor shows for the first half
	selectionAlpha    = 0.35                    // Of the cursor's color, for the highlight behind the selected text
	placeholderAlpha  = 0.5                     // Of the text's color
)

// The editing state of the text input that has the keyboard. Only one input has it at a time, so there is only one of these (see uiGlobals.edit)
type textEdit struct {
	id     eid // The input that it belongs to. It starts over when another input gets the keyboard
	cursor int // Byte index into the text, always on a rune boundary
	anchor int // The other end of the selection, which is the text between it and the cursor. Equal to the cursor when nothing is selected
	scroll int // Byte index of the first rune that is shown, so that a text wider (or with several lines, taller) than the input keeps the cursor in view

	undo, redo []textSnapshot
	lastKind   editKind // What the last edit was, so that a run of typing or deleting is undone as one step

	lastActive time.Time // The last edit, move or click. The cursor blink restarts from it, so the cursor shows while they're working
	clicks     clickTracker
	dragging   bool // A drag that started in the input, which selects as it goes
}

type textSnapshot struct {
	str            string
	cursor, anchor int
}

type editKind uint8

const (
	editNone     editKind = iota // Not an edit, ie a move. It ends a run of typing
	editTyping                   // Runs of these are one undo step
	editDeleting                 // Runs of these are one undo step
	editOther                    // Each of these is its own undo step, ie a paste or a cut
)

// Gives the keyboard to the input, with the cursor at the byte index
// Note: The index is clamped to the text when the input is drawn, so a large one puts the cursor at the end
func (g *uiGlobals) beginEdit(id eid, cursor int) {
	g.focusId = id
	g.focusSeen = true // Note: So that focusing before the element is first drawn doesn't drop the focus on the next Clear

	e := &g.edit
	undo, redo := e.undo[:0], e.redo[:0]
	*e = textEdit{
		id:         id,
		cursor:     cursor,
		anchor:     cursor,
		undo:       undo,
		redo:       redo,
		lastActive: time.Now(),
	}
}

// Returns the start and end of the selection
func (e *textEdit) selection() (int, int) {
	return min(e.cursor, e.anchor), max(e.cursor, e.anchor)
}

func (e *textEdit) hasSelection() bool {
	return e.cursor != e.anchor
}

// Keeps the cursor, the selection and the scroll inside the text and on rune boundaries. The text can change from outside the input between frames
func (e *textEdit) clamp(str string) {
	e.cursor = runeBoundary(str, e.cursor)
	e.anchor = runeBoundary(str, e.anchor)
	e.scroll = runeBoundary(str, e.scroll)
}

func (e *textEdit) touch() {
	e.lastActive = time.Now()
}

// Moves the cursor. The selection goes with it, unless it is being extended
func (e *textEdit) moveTo(idx int, extend bool) {
	e.cursor = idx
	if !extend {
		e.anchor = idx
	}
	e.lastKind = editNone
	e.touch()
}

// Saves the text for undo before an edit of the kind. A run of typing or deleting only saves before its first edit
func (e *textEdit) record(str string, kind editKind) {
	if kind != editOther && kind == e.lastKind {
		return
	}

	e.undo = append(e.undo, textSnapshot{str, e.cursor, e.anchor})
	if len(e.undo) > maxUndoSteps {
		e.undo = append(e.undo[:0], e.undo[1:]...)
	}
	e.redo = e.redo[:0]
	e.lastKind = kind
}

// Replaces the selection with the text, and puts the cursor after it. Returns the new text
// Note: With a MaxLen, only as much of the insert goes in as fits
func (e *textEdit) replaceSelection(str, insert string, maxLen int, kind editKind) string {
	start, end := e.selection()
	if maxLen > 0 {
		insert = fitBytes(insert, maxLen-(len(str)-(end-start)))
	}
	if insert == "" && start == end {
		return str
	} // Nothing changes

	e.record(str, kind)
	str = str[:start] + insert + str[end:]
	e.cursor = start + len(insert)
	e.anchor = e.cursor
	e.touch()
	return str
}

// Deletes the text between the two byte indexes, or the selection if there is one. Returns the new text
func (e *textEdit) deleteRange(str string, a, b int) string {
	if !e.hasSelection() {
		e.anchor, e.cursor = a, b
	}
	return e.replaceSelection(str, "", 0, editDeleting)
}

// Steps back through the undo history, or forward through the redo history, keeping the text it leaves for the other one. Returns the new text
func (e *textEdit) step(str string, from, to *[]textSnapshot) string {
	if len(*from) == 0 {
		return str
	}

	last := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	*to = append(*to, textSnapshot{str, e.cursor, e.anchor})

	e.cursor, e.anchor = last.cursor, last.anchor
	e.lastKind = editNone
	e.touch()
	return last.str
}

func (e *textEdit) selectedText(str string) string {
	start, end := e.selection()
	return str[start:end]
}

// Applies this frame's keyboard to the text. Returns the new text
// Note: Moving between rows uses the layout from the start of the frame. It's only off on a frame that both edits the text and moves, which the clamp afterwards keeps safe
func (e *textEdit) handleKeys(str string, config TextInputConfig, layout *textLayout) string {
	win := global.win
	pressed := func(key glitch.Key) bool {
		return win.JustPressed(key) || win.Repeated(key)
	}

	// Note: Each key reads the modifiers that came with its own press (see glitch.Window.KeyMods), rather than asking which modifiers are down. A modifier can look held after its release went missing, and then every letter would be a shortcut

	// Returns true if the key was pressed with Ctrl (Cmd on macOS) this frame. If repeats is set, the key repeating while it's held counts too
	shortcut := func(key glitch.Key, repeats bool) bool {
		if !win.JustPressed(key) && !(repeats && win.Repeated(key)) {
			return false
		}
		m := win.KeyMods(key)
		return (m.Has(glitch.ModControl) || m.Has(glitch.ModSuper)) && !m.Has(glitch.ModAlt) // Note: Not with Alt, because AltGr sends Ctrl and Alt together, and it types
	}
	// Returns how the modifiers that came with the key change what it does: shift extends the selection, byWord moves a word (Ctrl, or Option on macOS), and toEnd moves to the end of the row (Cmd on macOS)
	cursorMods := func(key glitch.Key) (shift, byWord, toEnd bool) {
		m := win.KeyMods(key)
		return m.Has(glitch.ModShift), m.Has(glitch.ModControl) || m.Has(glitch.ModAlt), m.Has(glitch.ModSuper)
	}

	// Note: Typed text never holds a shortcut's letter (ie the 'a' of Ctrl+A), because the window only types keypresses that aren't shortcuts
	if typed := win.Typed(); len(typed) > 0 {
		str = e.replaceSelection(str, layout.filter(string(typed)), config.MaxLen, editTyping)
	}
	if layout.multiline && (pressed(glitch.KeyEnter) || pressed(glitch.KeyKPEnter)) {
		str = e.replaceSelection(str, "\n", config.MaxLen, editTyping)
	}

	switch {
	case shortcut(glitch.KeyA, false):
		e.anchor = 0
		e.moveTo(len(str), true)
	case shortcut(glitch.KeyC, false):
		if e.hasSelection() {
			win.SetClipboard(e.selectedText(str))
		}
	case shortcut(glitch.KeyX, false):
		if e.hasSelection() {
			win.SetClipboard(e.selectedText(str))
			str = e.replaceSelection(str, "", 0, editOther)
		}
	case shortcut(glitch.KeyV, false):
		// Note: Empty in the browser, where pasted text comes in through Window.Pasted instead
		str = e.replaceSelection(str, layout.filter(win.Clipboard()), config.MaxLen, editOther)
	case shortcut(glitch.KeyY, true), shortcut(glitch.KeyZ, true) && win.KeyMods(glitch.KeyZ).Has(glitch.ModShift):
		str = e.step(str, &e.redo, &e.undo)
	case shortcut(glitch.KeyZ, true):
		str = e.step(str, &e.undo, &e.redo)
	}
	if pasted := win.Pasted(); pasted != "" {
		str = e.replaceSelection(str, layout.filter(pasted), config.MaxLen, editOther)
	}

	rowStart, rowEnd := layout.rowAround(e.cursor)
	rowStart, rowEnd = runeBoundary(str, rowStart), runeBoundary(str, rowEnd) // Note: Kept inside the text, which an edit above can have shortened
	if pressed(glitch.KeyBackspace) {
		_, byWord, toEnd := cursorMods(glitch.KeyBackspace)
		start := prevRune(str, e.cursor)
		if toEnd {
			start = rowStart
		} else if byWord {
			start = findWordIndexLeft(str, e.cursor)
		}
		str = e.deleteRange(str, start, e.cursor)
	}
	if pressed(glitch.KeyDelete) {
		_, byWord, toEnd := cursorMods(glitch.KeyDelete)
		end := nextRune(str, e.cursor)
		if toEnd {
			end = rowEnd
		} else if byWord {
			end = findWordIndexRight(str, e.cursor)
		}
		str = e.deleteRange(str, e.cursor, end)
	}

	if pressed(glitch.KeyLeft) {
		shift, byWord, toEnd := cursorMods(glitch.KeyLeft)
		start, _ := e.selection()
		switch {
		case toEnd:
			e.moveTo(rowStart, shift)
		case byWord:
			e.moveTo(findWordIndexLeft(str, e.cursor), shift)
		case e.hasSelection() && !shift:
			e.moveTo(start, false) // Note: Collapses to the left end of the selection, rather than moving past it
		default:
			e.moveTo(prevRune(str, e.cursor), shift)
		}
	}
	if pressed(glitch.KeyRight) {
		shift, byWord, toEnd := cursorMods(glitch.KeyRight)
		_, end := e.selection()
		switch {
		case toEnd:
			e.moveTo(rowEnd, shift)
		case byWord:
			e.moveTo(findWordIndexRight(str, e.cursor), shift)
		case e.hasSelection() && !shift:
			e.moveTo(end, false)
		default:
			e.moveTo(nextRune(str, e.cursor), shift)
		}
	}
	if layout.multiline {
		if pressed(glitch.KeyUp) {
			shift, _, toEnd := cursorMods(glitch.KeyUp)
			if toEnd {
				e.moveTo(0, shift)
			} else {
				e.moveTo(layout.indexAbove(e.cursor), shift)
			}
		}
		if pressed(glitch.KeyDown) {
			shift, _, toEnd := cursorMods(glitch.KeyDown)
			if toEnd {
				e.moveTo(len(str), shift)
			} else {
				e.moveTo(layout.indexBelow(e.cursor), shift)
			}
		}
	}
	if win.JustPressed(glitch.KeyHome) {
		m := win.KeyMods(glitch.KeyHome)
		shift := m.Has(glitch.ModShift)
		if m.Has(glitch.ModControl) {
			e.moveTo(0, shift)
		} else {
			e.moveTo(rowStart, shift)
		}
	}
	if win.JustPressed(glitch.KeyEnd) {
		m := win.KeyMods(glitch.KeyEnd)
		shift := m.Has(glitch.ModShift)
		if m.Has(glitch.ModControl) {
			e.moveTo(len(str), shift)
		} else {
			e.moveTo(rowEnd, shift)
		}
	}

	return str
}

// Applies this frame's mouse to the cursor: a click puts it where it lands, a drag selects, shift extends the selection, and a double click selects a word
func (e *textEdit) handleMouse(str string, hot bool, layout *textLayout) {
	if hot && global.pointer.pressed[PointerPrimary] {
		idx := layout.indexAt(str, global.pointer.pos)
		e.dragging = pressSelection(str, idx, &e.anchor, &e.cursor, &e.clicks)
		e.lastKind = editNone
		e.touch()
	}

	if e.dragging {
		if !global.pointer.down[PointerPrimary] {
			e.dragging = false
		} else {
			e.moveTo(layout.indexAt(str, global.pointer.pos), true)
			global.mouseCaught = true // Note: The drag keeps the mouse even after it leaves the input, so it isn't also an attack
		}
	}
}

// Where the text of an input sits on the screen, and the part of it that is shown
// Note: One line and several lines share it. A single line is one row that scrolls across, and several lines are wrapped rows that scroll down
type textLayout struct {
	area      glitch.Rect // Inside of the text padding
	top       float64     // The top of the first row that is shown
	rowHeight float64     // On the screen
	scale     float64     // Of the text, on top of the font scale
	multiline bool

	// Note: Reused between frames, see uiGlobals.textLayout
	carets []glitch.TextCaret // One in front of each rune and one at the end, laid out like a wrapped text is drawn. X is in the units of the font scale, from the start of the caret's row
	rows   []textRow          // The rows that are shown, top first
}

// A row of an input that is shown
type textRow struct {
	start, end  int     // The bytes that are shown. A newline, or a space that the row wraps at, sits just past the end
	first, last int     // The carets of the start and the end
	x           float64 // The caret x that the row is shown from. Past 0 when a single line has scrolled
}

// Lays out the text in the rect. The scroll keeps the cursor in view when the edit is given, ie for the input that has the keyboard. Others show the start of their text
func (l *textLayout) update(str string, rect glitch.Rect, t TextStyle, lines int, e *textEdit) {
	lines = max(1, lines)
	l.multiline = lines > 1
	l.area = rect.Unpad(t.padding)
	l.scale = inputTextScale(l.area, t, lines)
	l.rowHeight = global.atlas.UngappedLineHeight() * global.fontScale * l.scale

	block := l.area.FullAnchorOLD(glm.R(0, 0, 0, float64(lines)*l.rowHeight), glitch.Vec2{0, t.anchor.Y}, glitch.Vec2{0, t.pivot.Y})
	l.top = block.Max.Y

	l.carets, _ = global.atlas.AppendCarets(l.carets[:0], str, global.fontScale, l.multiline, l.area.W()/l.scale)
	if l.multiline {
		l.showRows(lines, e)
	} else {
		l.showLine(str, e)
	}
}

// Shows as much of a single line as fits from the scroll, which first moves to keep the cursor in view
func (l *textLayout) showLine(str string, e *textEdit) {
	start := 0
	if e != nil {
		e.scroll = min(e.scroll, e.cursor)
		for e.scroll < e.cursor && l.widthBetween(e.scroll, e.cursor) > l.area.W() {
			e.scroll = nextRune(str, e.scroll) // Note: Moves the start up until the cursor fits
		}
		for e.scroll > 0 && l.widthBetween(prevRune(str, e.scroll), len(str)) <= l.area.W() {
			e.scroll = prevRune(str, e.scroll) // Note: Pulls the start back while the rest still fits, ie after deleting from the end
		}
		start = e.scroll
	}

	row := textRow{first: l.caretAt(start)}
	row.x = l.carets[row.first].X
	row.last = row.first
	for row.last+1 < len(l.carets) && (l.carets[row.last+1].X-row.x)*l.scale <= l.area.W() {
		row.last++
	}
	row.start, row.end = l.carets[row.first].Index, l.carets[row.last].Index
	l.rows = append(l.rows[:0], row)
}

// Shows the rows that fit from the scroll's row, which first moves to keep the cursor's row in view
func (l *textLayout) showRows(lines int, e *textEdit) {
	first := 0
	if e != nil {
		lastRow := l.carets[len(l.carets)-1].Row
		cursorRow := l.carets[l.caretAt(e.cursor)].Row
		first = l.carets[l.caretAt(e.scroll)].Row
		first = min(first, cursorRow)               // Note: Up to the cursor
		first = max(first, cursorRow-lines+1)       // Note: Down to the cursor
		first = min(first, max(0, lastRow-lines+1)) // Note: Pulls back while the rows below still fit, ie after deleting from the end
	}

	l.rows = l.rows[:0]
	for i, c := range l.carets {
		if c.Row < first {
			continue
		}
		if c.Row >= first+lines {
			break
		}
		if len(l.rows) == 0 || l.carets[l.rows[len(l.rows)-1].first].Row != c.Row {
			l.rows = append(l.rows, textRow{start: c.Index, first: i})
		}
		row := &l.rows[len(l.rows)-1]
		row.end, row.last = c.Index, i
	}

	if e != nil {
		e.scroll = l.rows[0].start
	}
}

// Returns the caret of the byte index, or the end caret past the text
func (l *textLayout) caretAt(idx int) int {
	at, _ := slices.BinarySearchFunc(l.carets, idx, func(c glitch.TextCaret, idx int) int { return c.Index - idx })
	return min(at, len(l.carets)-1)
}

// Returns the first and last carets of the row
func (l *textLayout) rowCarets(row int) (int, int) {
	first, _ := slices.BinarySearchFunc(l.carets, row, func(c glitch.TextCaret, row int) int { return c.Row - row })
	first = min(first, len(l.carets)-1)
	last := first
	for last+1 < len(l.carets) && l.carets[last+1].Row == row {
		last++
	}
	return first, last
}

// Returns the byte index of the caret from first to last that is nearest to the x, in the units of the carets
func (l *textLayout) nearest(first, last int, x float64) int {
	best := first
	for i := first + 1; i <= last; i++ {
		if abs(l.carets[i].X-x) < abs(l.carets[best].X-x) {
			best = i
		}
	}
	return l.carets[best].Index
}

// Returns the start and end of the row that the byte index is on, which is the whole text for a single line
func (l *textLayout) rowAround(idx int) (int, int) {
	first, last := l.rowCarets(l.carets[l.caretAt(idx)].Row)
	return l.carets[first].Index, l.carets[last].Index
}

// Returns the byte index on the row above, nearest across to the byte index. From the first row it's the start of the text
func (l *textLayout) indexAbove(idx int) int {
	c := l.carets[l.caretAt(idx)]
	if c.Row == 0 {
		return 0
	}
	first, last := l.rowCarets(c.Row - 1)
	return l.nearest(first, last, c.X)
}

// Returns the byte index on the row below, nearest across to the byte index. From the last row it's the end of the text
func (l *textLayout) indexBelow(idx int) int {
	c := l.carets[l.caretAt(idx)]
	end := l.carets[len(l.carets)-1]
	if c.Row == end.Row {
		return end.Index
	}
	first, last := l.rowCarets(c.Row + 1)
	return l.nearest(first, last, c.X)
}

// The width on the screen between two byte indexes on one row
func (l *textLayout) widthBetween(a, b int) float64 {
	return (l.carets[l.caretAt(b)].X - l.carets[l.caretAt(a)].X) * l.scale
}

// The width that the text takes up at the layout's scale
func (l *textLayout) width(str string) float64 {
	w := 0.0
	for _, r := range str {
		w += global.atlas.RuneAdvance(r, global.fontScale) * l.scale
	}
	return w
}

// Returns the x on the screen of the byte index. An index outside of what the row shows is put at the nearest edge of it
func (l *textLayout) xOf(row textRow, idx int) float64 {
	at := clamp(row.first, row.last, l.caretAt(idx))
	return l.area.Min.X + (l.carets[at].X-row.x)*l.scale
}

// Returns the rune boundary nearest to the position on the screen. Past an edge it is the rune just beyond what is shown, so that a drag past the edge scrolls
func (l *textLayout) indexAt(str string, pos glm.Vec2) int {
	first, last := l.rows[0], l.rows[len(l.rows)-1]
	if l.multiline {
		if pos.Y > l.area.Max.Y && first.start > 0 {
			return prevRune(str, first.start) // Note: The end of the row above
		}
		if pos.Y < l.area.Min.Y && last.end < len(str) {
			return nextRune(str, last.end) // Note: The start of the row below
		}
	} else {
		if pos.X < l.area.Min.X && first.start > 0 {
			return prevRune(str, first.start)
		}
		if pos.X > l.area.Max.X && last.end < len(str) {
			return nextRune(str, last.end)
		}
	}

	i := clamp(0, len(l.rows)-1, int(math.Floor((l.top-pos.Y)/l.rowHeight)))
	row := l.rows[i]
	return l.nearest(row.first, row.last, row.x+(pos.X-l.area.Min.X)/l.scale)
}

// Returns the rect across the shown row from one x to another
func (l *textLayout) rowRect(i int, x1, x2 float64) glitch.Rect {
	top := l.top - float64(i)*l.rowHeight
	return glm.R(x1, top-l.rowHeight, x2, top)
}

// Keeps only the characters that the input takes, see filterText
func (l *textLayout) filter(str string) string {
	return filterText(str, l.multiline)
}

// The scale that the text of an input is drawn at, on top of the font scale
// Note: An auto fit style fits its rows of text to the height of the input, rather than fitting the whole text into it, so the text doesn't shrink as it's typed
func inputTextScale(area glitch.Rect, t TextStyle, lines int) float64 {
	if !t.autoFit {
		return t.scale
	}

	scale := area.H() / (global.atlas.UngappedLineHeight() * global.fontScale * float64(lines))
	if t.fitInteger {
		scale = max(1, float64(int(scale)))
	}
	return scale
}

// Draws text on a shown row at the layout's scale, from the left of the area
func (l *textLayout) drawRow(i int, str string, t TextStyle) {
	if str == "" {
		return
	}

	text := global.getText(str, t, l.area)
	x := l.area.Min.X
	text.RectDrawColorMask(global.sorter, l.rowRect(i, x, x+text.Bounds().W()*l.scale), t.color)
}

func textInputId(id eid, str *string, rect glitch.Rect, style Style, config TextInputConfig, cursor SpriteStyle, cursorWidth float64) {
	resp := WidgetResp{}
	resp.hoverable(id, rect)
	global.nav.addCandidate(id, rect)
	justFocused := resp.focusOnClick(id)

	// Note: Always left aligned, so that the cursor and the selection line up with the text, and an empty input has its cursor at the start
	t := style.Text
	t.anchor.X, t.pivot.X = 0, 0

	layout := &global.textLayout
	e := &global.edit
	focused := global.focusId == id
	if focused {
		global.focusSeen = true
		// Note: A new edit every time the input gets the keyboard, so that the undo history of an earlier one doesn't carry over
		if justFocused || e.id != id {
			global.beginEdit(id, len(*str))
		}
		e.clamp(*str)

		layout.update(*str, rect, t, config.Lines, e)
		e.handleMouse(*str, global.hotId == id, layout)
		*str = e.handleKeys(*str, config, layout)
		e.clamp(*str)
		layout.update(*str, rect, t, config.Lines, e)
	} else {
		layout.update(*str, rect, t, config.Lines, nil)
	}

	doWidget(id, "", wmDrawPanel, style, rect)

	if *str == "" {
		placeholder := t
		placeholder.color = t.color.Mult(glm.Alpha(placeholderAlpha))
		hint := config.Placeholder
		for hint != "" && layout.width(hint) > layout.area.W() {
			hint = hint[:prevRune(hint, len(hint))] // Note: Cut to the input, like a long text is
		}
		layout.drawRow(0, hint, placeholder)
	} else {
		selStart, selEnd := e.selection()
		showSelection := focused && e.hasSelection()
		selected := SpriteStyle{cursor.sprite, cursor.color.Mult(glm.Alpha(selectionAlpha)), 0}
		for i, row := range layout.rows {
			if a, b := max(selStart, row.start), min(selEnd, row.end); showSelection && a < b {
				drawSprite(layout.rowRect(i, layout.xOf(row, a), layout.xOf(row, b)), selected)
			}
			layout.drawRow(i, (*str)[row.start:row.end], t)
		}
	}

	if focused && time.Since(e.lastActive)%cursorBlinkPeriod < cursorBlinkPeriod/2 {
		for i, row := range layout.rows {
			if row.start <= e.cursor && e.cursor <= row.end {
				x := layout.xOf(row, e.cursor)
				drawSprite(layout.rowRect(i, x, x+cursorWidth), cursor)
				break
			}
		}
	}
}

// --------------------------------------------------------------------------------
// - Text helpers
// --------------------------------------------------------------------------------
// The runes between words, for moving and deleting by word, and for selecting a word
const wordBreaks = " \n"

func findWordIndexLeft(str string, cursorPos int) int {
	lastIndex := strings.LastIndexAny(strings.TrimRight(str[:cursorPos], wordBreaks), wordBreaks)
	if lastIndex < 0 {
		// Means there were no spaces, find start
		return 0
	}
	return lastIndex + 1 // To give back the " "
}

func findWordIndexRight(str string, cursorPos int) int {
	trimmed := strings.TrimLeft(str[cursorPos:], wordBreaks)
	trimAmount := len(str[cursorPos:]) - len(trimmed)
	lastIndex := strings.IndexAny(trimmed, wordBreaks)
	if lastIndex < 0 {
		// Means there were no spaces, find end
		return len(str)
	}
	return cursorPos + lastIndex + trimAmount
}

// Returns the start and end of the word at the byte index, or of the run of spaces if it's on one
func wordAt(str string, idx int) (int, int) {
	if str == "" {
		return 0, 0
	}

	at := idx
	if at >= len(str) {
		at = prevRune(str, len(str))
	}
	r, _ := utf8.DecodeRuneInString(str[at:])
	onSpace := strings.ContainsRune(wordBreaks, r)

	start := at
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(str[:start])
		if strings.ContainsRune(wordBreaks, r) != onSpace {
			break
		}
		start -= size
	}
	end := at
	for end < len(str) {
		r, size := utf8.DecodeRuneInString(str[end:])
		if strings.ContainsRune(wordBreaks, r) != onSpace {
			break
		}
		end += size
	}
	return start, end
}

// Returns the byte index of the rune before the index, or 0 at the start
func prevRune(str string, idx int) int {
	_, size := utf8.DecodeLastRuneInString(str[:idx])
	return idx - size
}

// Returns the byte index of the rune after the index, or the length at the end
func nextRune(str string, idx int) int {
	_, size := utf8.DecodeRuneInString(str[idx:])
	return idx + size
}

// Returns the index clamped into the string, and moved back onto a rune boundary
func runeBoundary(str string, idx int) int {
	idx = clamp(0, len(str), idx)
	for idx > 0 && idx < len(str) && !utf8.RuneStart(str[idx]) {
		idx--
	}
	return idx
}

// Returns as much of the start of the string as fits in n bytes, without cutting a rune in half
func fitBytes(str string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(str) <= n {
		return str
	}
	return str[:runeBoundary(str, n)]
}

// Drops control characters, so typed or pasted text fits the input. Newlines are kept when it has several lines
func filterText(str string, keepNewlines bool) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' && keepNewlines {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, str)
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
