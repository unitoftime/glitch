package ui

import (
	"cmp"
	"fmt"
	"math"

	"github.com/unitoftime/flow/glm"
	"github.com/unitoftime/glitch"
)

// --------------------------------------------------------------------------------
// - Widgets
// --------------------------------------------------------------------------------
type widget struct {
	id eid

	// Recompute each frame
	relPos       glitch.Vec2 // Position relative to parent position
	computedSize glitch.Vec2
	rect         glitch.Rect // The actual bounding rect for the draw
}

type widgetMask uint64

const (
	wmHoverable widgetMask = 1 << iota
	wmClickable
	wmDrawPanel
	wmDrawText
	wmDropSlot
	wmDragItem
	// wmDragY
)

func (m widgetMask) Get(m2 widgetMask) bool {
	return (m & m2) != 0
}

type WidgetResp struct {
	id        eid
	droppedId eid
	textRect  glitch.Rect
	mousePos  glitch.Vec2
	// mouseDragDelta glitch.Vec2
	Pressed  bool
	Repeated bool
	Held     bool
	Released bool
	Dragging bool
}

func (resp *WidgetResp) clickable(id eid) {
	if global.activeId == id {
		resp.Held = true
		if !global.pointer.down[PointerPrimary] {
			global.activeId = invalidId
			if global.hotId == id {
				resp.Released = true
			}
		}
	} else if global.hotId == id {
		if global.pointer.pressed[PointerPrimary] {
			resp.Pressed = true
			global.activeId = id // TODO: should maybe do tmpActiveId and flip it so that the interaction ordering works?
		}
	}

	if global.activeId == id {
		if global.pointer.repeated[PointerPrimary] {
			resp.Repeated = true
			global.activeId = id // TODO: should maybe do tmpActiveId and flip it so that the interaction ordering works?
		}
	}
}

func (resp *WidgetResp) hoverOnly(id eid, rect glitch.Rect) {
	global.trackHoverOnly(id, rect)
}

func (resp *WidgetResp) hoverable(id eid, rect glitch.Rect) {
	global.trackHover(id, rect)
}

func clamp[T cmp.Ordered](start, end T, val T) T {
	return min(max(val, start), end)
}

// Returns the handle's position along the slider track as a ratio, and the track distance of a single step
// Both are zero for an empty range so that sliders never produce NaN or Inf values
func sliderTrack(val, min, max, step, trackLength float64) (ratio, trackStep float64) {
	delta := max - min
	if delta <= 0 {
		return 0, 0
	}
	return (val - min) / delta, trackLength / (delta / step)
}

// Returns true if currently dragging
func (resp *WidgetResp) smoothDrag(rect *glitch.Rect, bounds glitch.Rect, step glitch.Vec2) {
	if resp.Held {
		halfWidth := rect.W() / 2.0
		halfHeight := rect.H() / 2.0
		pos := global.pointer.pos
		// snap based on step
		// Note: - 0.5 because we draw based on the center point of the slider
		// TODO: There's a bug where it seems to be 1px off the snap point in some cases.
		if step.X > 0 {
			pos.X = (math.Round(pos.X / step.X)) * step.X
		}
		if step.Y > 0 {
			pos.Y = (math.Round(pos.Y / step.Y)) * step.Y
		}

		// pos.X = min(max(pos.X, bounds.Min.X), bounds.Max.X)
		// pos.Y = min(max(pos.Y, bounds.Min.Y), bounds.Max.Y)
		pos.X = clamp(bounds.Min.X+halfWidth, bounds.Max.X-halfWidth, pos.X)
		pos.Y = clamp(bounds.Min.Y+halfHeight, bounds.Max.Y-halfHeight, pos.Y)

		*rect = rect.WithCenter(pos)
	}
}

// Gives the widget the keyboard when it is clicked, and takes it away when the mouse clicks anywhere else
// Returns true if we just focused this widget
func (resp *WidgetResp) focusOnClick(id eid) bool {
	ret := false
	if global.focusId == id {
		if global.pointer.pressed[PointerPrimary] {
			if global.lastHotId != id {
				// If we are focused, but not hot this frame and we click, then the user has clicked off the input field
				global.focusId = invalidId
			}
		}
	} else if global.hotId == id {
		if global.pointer.pressed[PointerPrimary] {
			ret = true
			global.focusId = id
		}
	}
	return ret
}

func doWidget(id eid, text string, mask widgetMask, style Style, rect glitch.Rect) WidgetResp {
	// style.Text = gStyle.textStyle

	resp := WidgetResp{}

	// -- Clicking and Releasing ---
	if mask.Get(wmClickable) {
		resp.clickable(id)
	}

	// // -- DragY --
	// if mask.Get(wmDragY) {
	// 	if resp.held {
	// 		rect = rect.WithCenter(glitch.Vec2{rect.Center().X, global.pointer.pos.Y})
	// 	}
	// }

	// -- Drop Slot --
	if mask.Get(wmDropSlot) {
		if global.hotId == id {
			// if global.win.JustReleased(glitch.MouseButtonLeft) {
			if !global.pointer.down[PointerPrimary] {
				// Note: Only an actual drag can be dropped, not any active element (eg a focused text input or a held button)
				if global.dragId != invalidId {
					global.stopDragging = true
					resp.droppedId = global.dragId
					if global.activeId == global.dragId {
						global.activeId = invalidId
					}
					global.dragId = invalidId
				}
			}
		}
	}

	// -- Drag Item --
	if mask.Get(wmDragItem) {
		if global.dragId == id {
			// If we are currently dragging this item
			resp.Dragging = true
			global.dragSeen = true
			// TODO: Do I need this?
			// global.mouseCaught = true // Because we are actively dragging, the mouse should be captured

			if !global.pointer.down[PointerPrimary] {
				// Indicates that we want to stop dragging at the end of the frame
				global.stopDragging = true
			}

		} else if global.downId == id {
			// buttonHover = true
			if global.pointer.pos.Sub(global.mouseDownPos).Len() > itemDragThreshold {
				// fmt.Println("Drag:", elem)
				global.activeId = id
				global.dragId = id
				global.dragSeen = true
				global.downId = invalidId
				// } else if global.win.JustReleased(glitch.MouseButtonLeft) {
			} else if !global.pointer.down[PointerPrimary] {
				// fmt.Println("Click:", elem)
				resp.Released = true // buttonClick = true
				global.downId = invalidId
			}

			// global.trackHover(id, rect)
		} else if global.hotId == id {
			// if global.win.JustReleased(glitch.MouseButtonLeft) {
			// 	dropSlot = true
			// }

			// buttonHover = true
			if global.pointer.pressed[PointerPrimary] {
				// fmt.Println("Down:", elem)
				global.downId = id
				global.mouseDownPos = global.pointer.pos
			}
		}
	}

	// -- Hovering ---
	if !resp.Dragging { // Note: You cant hover an item that you are dragging
		if mask.Get(wmHoverable) {
			resp.hoverable(id, rect)
			if mask.Get(wmClickable | wmDragItem | wmDropSlot) {
				global.nav.addCandidate(id, rect)
			}
		}
	} else {
		// Because we are draging we want to mark the mouse as captured
		global.mouseCaught = true
	}

	if resp.Dragging {
		if global.drawDraggedDrawers {
			rect = rect.WithCenter(global.pointer.pos)
			lastLayer := global.sorter.Layer()
			global.sorter.SetLayer(global.dragItemLayer)
			defer global.sorter.SetLayer(lastLayer)

			// -- Drawing Panels ---
			if mask.Get(wmDrawPanel) {
				// TODO: Do I need to differentiate for dragged item? Or just use pressed style
				// drawSprite(rect, style.Pressed)
				drawSprite(rect, style.Normal.Color(glitch.RGBA{0.5, 0.5, 0.5, 0.5}))
			}

			// -- Drawing Text ---
			if mask.Get(wmDrawText) {
				resp.textRect = drawText(text, rect, style.Text)
			}
		}
	} else {

		// -- Drawing Panels ---
		// Note: downId is for wmDragItem
		if mask.Get(wmDrawPanel) {
			drawSprite(rect, style.state(global.activeId == id || global.focusId == id || global.downId == id, global.hotId == id))
		}

		// -- Drawing Text ---
		if mask.Get(wmDrawText) {
			resp.textRect = drawText(text, rect, style.Text)
		}
	}

	return resp
}

func drawSprite(rect glitch.Rect, style SpriteStyle) {
	if style.sprite == nil {
		return
	}
	if style.rot != 0 {
		matrix := glitch.Mat4Ident
		matrix.
			Scale(rect.W()/style.sprite.Bounds().W(), rect.H()/style.sprite.Bounds().H(), 1).
			RotateZ(style.rot).
			Translate(rect.W()/2+rect.Min.X, rect.H()/2+rect.Min.Y, 0)
		style.sprite.DrawColorMask(global.sorter, matrix, style.color)
	} else {
		style.sprite.RectDrawColorMask(global.sorter, rect, style.color)
	}

	// TODO: add back
	// g.appendUnionBounds(rect)
	drawDebug(rect)
}

// Returns the rectangular bounds of the drawn text
func drawText(str string, rect glitch.Rect, t TextStyle) glitch.Rect {
	if str == "" {
		return rect
	} // TODO: Return empty?

	text := global.getText(str, t, rect)

	rect = placeText(text.Bounds(), rect, t)

	// rect = rectSnap(rect)
	text.RectDrawColorMask(global.sorter, rect, t.color)

	// global.appendUnionBounds(rect)
	drawDebug(rect)
	return rect
}

func MeasureTextSize(str string, t TextStyle) glm.Vec2 {
	if str == "" {
		return glm.Vec2{}
	}

	textBounds := global.atlas.Measure(str, global.fontScale)
	textBounds = textBounds.Scaled(t.scale)
	textSize := glm.Vec2{textBounds.W(), textBounds.H()}

	padSize := glm.Vec2{
		t.padding.Min.X + t.padding.Max.X,
		t.padding.Min.Y + t.padding.Max.Y,
	}

	return textSize.Add(padSize)
}

// Returns the size of the text, padding and all, wrapped at the width if the style wraps (See: TextStyle.WordWrap)
// Note: For sizing a box to its text before it's drawn (ie a deferred layout)
func MeasureTextWrapped(str string, width float64, t TextStyle) glm.Vec2 {
	if !t.wordWrap {
		return MeasureTextSize(str, t)
	}
	if str == "" {
		return glm.Vec2{}
	}
	padW := t.padding.Min.X + t.padding.Max.X
	padH := t.padding.Min.Y + t.padding.Max.Y
	// Note: Into a rect of no height, because only its width wraps the text. A huge height (ie math.MaxFloat32) would place the text out where a float can't tell its top from its bottom, and measure it as no height at all
	bounds := MeasureText(str, glm.R(0, 0, width, 0), t)
	return glm.Vec2{bounds.W() + padW, bounds.H() + padH}
}

// Returns the rectangular bounds of the drawn text
func MeasureText(str string, rect glitch.Rect, t TextStyle) glitch.Rect {
	if str == "" {
		return glitch.Rect{}
	}

	// text := global.getText(str, t)
	textBounds := glm.Rect{}
	if t.wordWrap {
		wrapRect := rect.Scaled(1.0 / (t.scale)) // TODO: a bit hacky
		textBounds = global.atlas.MeasureWrapped(str, global.fontScale, wrapRect)
	} else {
		textBounds = global.atlas.Measure(str, global.fontScale)
	}

	return placeText(textBounds, rect, t)
}

// Returns the rect that a text with these bounds (see glitch.Text.Bounds) is drawn into, inside of the rect with the style
// Note: The text's mesh is scaled from its bounds to this rect, then moved so that the mesh's origin is at its Min. See glitch.Text.RectDrawColorMask and PlacedText
func placeText(bounds glitch.Rect, rect glitch.Rect, t TextStyle) glitch.Rect {
	rect = rect.Unpad(t.padding)
	if t.autoFit {
		if t.fitInteger {
			intFitScale := math.Floor(bounds.FitScale(rect))
			return rect.FullAnchorOLD(bounds.Scaled(intFitScale), t.anchor, t.pivot)
		}
		return rect.FullAnchorOLD(bounds.ScaledToFit(rect), t.anchor, t.pivot)
	}
	return rect.FullAnchorOLD(bounds.Scaled(t.scale), t.anchor, t.pivot)
}

// Outlines the rect in the color, whether or not the debug mode is on (ie for a layout's own debug overlay)
func DebugOutline(rect glitch.Rect, color glitch.RGBA) {
	global.geomDraw.SetColor(color)
	global.geomDraw.Rectangle2(global.debugMesh, rect, 0.4)
	global.geomDraw.SetColor(glitch.RGBA{1, 0, 0, 1}) // Note: Back to drawDebug's color
}

func drawDebug(rect glitch.Rect) {
	if !global.debug {
		return
	}

	lineWidth := 0.4
	global.geomDraw.Rectangle2(global.debugMesh, rect, lineWidth)

	// m := global.geomDraw.Rectangle(rect, lineWidth)
	// m.Draw(global.sorter, glitch.Mat4Ident)
}

//--------------------------------------------------------------------------------
// - Widgets (Actual)
//--------------------------------------------------------------------------------
// func Button(label string) bool {
// 	style := buttonStyle
// 	mask := wmHoverable | wmClickable | wmDrawPanel | wmDrawText
// 	id := getId(label)
// 	text := removeDedup(label)

// 	// TODO: Obviously very inefficient. Some kind of measure function
// 	txt := global.getText(text, style.Text)

// 	rect := global.layout.Next(txt.Bounds())

// 	resp := doWidget(id, text, mask, style, rect)

// 	return resp.released
// }

// func Panel(label string) bool {
// 	style := panelStyle
// 	mask := wmHoverable | wmDrawPanel

// 	id := getId(label)
// 	text := removeDedup(label)

// 	// TODO: Obviously very inefficient. Some kind of measure function
// 	txt := global.getText(text, style.Text)

// 	rect := global.layout.Next(txt.Bounds())

// 	resp := doWidget(id, text, mask, style, rect)

// 	return resp.released
// }

// func simple(label string, rect glitch.Rect, mask widgetMask, style Style) widgetResp {
// 	id := getId(label)
// 	text := removeDedup(label)
// 	resp := doWidget(id, text, mask, style, rect)
// 	return resp
// }

// --------------------------------------------------------------------------------
// - Split widgets
// --------------------------------------------------------------------------------
// For widgets whose input and drawing happen at different points of the frame (ie a deferred layout, which answers a press while a screen declares it, then lays it out and draws it). Every widget answers its press from the hover tracked last frame, so the split doesn't change how it behaves

// An element's id (See: GetId)
type ElementId uint64

// Returns the id that a widget drawn with the label gets, so it counts toward the PushId stack and tells duplicate labels apart by order
func GetId(label string) ElementId {
	return ElementId(getId(label))
}

// The input and state of a split widget (See: Respond)
type Interaction struct {
	WidgetResp
	Hovered bool // The pointer is over it, or the nav's focus is (which moves the pointer)
	Down    bool // It's held, so it's drawn pressed
	Focused bool // The nav's focus is on it
}

// Answers the element's input for this frame, from the hover that Track tracked last frame
func Respond(id ElementId) Interaction {
	e := eid(id)
	resp := WidgetResp{}
	resp.clickable(e)
	n := &global.nav
	return Interaction{
		WidgetResp: resp,
		Hovered:    global.hotId == e,
		Down:       global.activeId == e || global.focusId == e,
		Focused:    n.active && n.hasFocus && n.focusId == e,
	}
}

// Tracks the element's hover where it's drawn, and makes it a stop of the nav group, for the next frame's Respond
// Note: Call it in draw order, because the last element tracked under the pointer takes the hover (ie a button over its panel)
func Track(id ElementId, rect glitch.Rect, group NavGroup) {
	e := eid(id)
	global.trackHover(e, rect)
	PushNavGroup(group)
	global.nav.addCandidate(e, rect)
	PopNavGroup()
}

// Draws a button's panel for its state, then its text
func DrawButton(text string, rect glitch.Rect, style Style, in Interaction) {
	drawSprite(rect, style.state(in.Down, in.Hovered))
	drawText(text, rect, style.Text)
}

// --------------------------------------------------------------------------------
func SmoothDragButton(label string, rect *glitch.Rect, bounds glitch.Rect, step glitch.Vec2, style Style) bool {
	id := getId(label)
	text := removeDedup(label)
	return smoothDragButtonId(id, text, rect, bounds, step, style)
}

func smoothDragButtonId(id eid, text string, rect *glitch.Rect, bounds glitch.Rect, step glitch.Vec2, style Style) bool {
	// mask := wmHoverable | wmClickable | wmDrawPanel | wmDrawText // | wmDragY
	mask := wmDrawPanel

	resp := WidgetResp{}
	resp.clickable(id)
	resp.smoothDrag(rect, bounds, step)
	resp.hoverable(id, *rect)

	doWidget(id, text, mask, style, *rect)

	return resp.Held
}

// Returns true while the pointer is over the rect. It doesn't block clicks (See: HoveredNoBlock), so it suits things like tooltips
func Hovered(label string, rect glitch.Rect) bool {
	return hovered(getId(label), rect)
}

// Like Hovered, but the nav can also focus the rect. For elements that only show something when hovered (ie a stat's tooltip), so that they can be reached without a mouse
func HoveredNav(label string, rect glitch.Rect) bool {
	id := getId(label)
	global.nav.addCandidate(id, rect)
	return hovered(id, rect)
}

func hovered(id eid, rect glitch.Rect) bool {
	resp := WidgetResp{}
	resp.hoverOnly(id, rect)
	return global.hoverOnlyId == id
}

func HoveredNoBlock(rect glitch.Rect) bool {
	return mouseCheck(rect, global.pointer.pos)
}

// func Text(label string, rect glitch.Rect) glitch.Rect {
// 	return TextExt(label, rect, gStyle.textStyle)
// }

// Draws the text on one line. Returns the rect that the text is drawn in
// Note: The text is drawn as it is, so a "##" is shown rather than starting an id like it does in a button's label. Text can come from players (ie a name like "Bob##x"), and cutting it there would let them pass for someone else
func TextExt(text string, rect glitch.Rect, textStyle TextStyle) glitch.Rect {
	style := Style{
		Text: textStyle,
	}

	mask := wmDrawText
	id := getId(text)
	resp := doWidget(id, text, mask, style, rect)
	return resp.textRect
}

func ButtonFull(label string, rect glitch.Rect, style Style) WidgetResp {
	mask := wmHoverable | wmClickable | wmDrawPanel | wmDrawText
	id := getId(label)
	text := removeDedup(label)
	resp := doWidget(id, text, mask, style, rect)

	return resp
}

func ButtonExt(label string, rect glitch.Rect, style Style) bool {
	resp := ButtonFull(label, rect, style)
	return resp.Released
}

// Toggles the value when clicked. Returns true if the value has changed
// Note: The label only identifies the checkbox (along with the PushId stack) and isn't drawn. Give each checkbox its own label,
// because duplicate labels are told apart by their draw order, which can shift between the press and the release (ie when a list scrolls)
func CheckboxExt(label string, val *bool, rect glitch.Rect, styleTrue, styleFalse Style) bool {
	style := styleTrue
	if !(*val) {
		style = styleFalse
	}

	mask := wmHoverable | wmClickable | wmDrawPanel
	resp := doWidget(getId(label), "", mask, style, rect)
	if resp.Released {
		*val = !(*val)
	}
	return resp.Released
}

// Toggles the value when clicked. Returns true if the value has changed (See: CheckboxExt)
func Checkbox(label string, val *bool, rect glitch.Rect) bool {
	return CheckboxExt(label, val, rect, gStyle.CheckboxTrue, gStyle.CheckboxFalse)
}

func Button(label string, rect glitch.Rect) bool {
	style := gStyle.Button
	return ButtonExt(label, rect, style)
}

func Button2(label string, rect glitch.Rect) bool {
	style := gStyle.Button
	return ButtonExt(label, rect, style)
}

func PanelExt(label string, rect glitch.Rect, style Style) bool {
	mask := wmHoverable | wmDrawPanel

	id := getId(label)
	text := removeDedup(label)

	resp := doWidget(id, text, mask, style, rect)

	return resp.Released
}

// A panel that also reports presses, for tracks that a handle sits on
func clickablePanel(label string, rect glitch.Rect, style Style) WidgetResp {
	mask := wmHoverable | wmClickable | wmDrawPanel

	id := getId(label)
	text := removeDedup(label)

	return doWidget(id, text, mask, style, rect)
}

func Panel2(label string, rect glitch.Rect) bool {
	return PanelExt(label, rect, gStyle.Panel)
}
func SpritePanel(sprite Drawer, rect glitch.Rect, color glitch.RGBA) bool {
	label := "##__p"
	style := NewStyle(sprite, color)
	return PanelExt(label, rect, style)
}

// Like a sprite but doens't hover
func Image(sprite Drawer, rect glitch.Rect, color glitch.RGBA) {
	drawSprite(rect, SpriteStyle{sprite, color, 0})
}

func RotatedImage(sprite Drawer, rect glitch.Rect, rot float64, color glitch.RGBA) {
	drawSprite(rect, SpriteStyle{sprite, color, rot})
}

func Sprite(sprite Drawer, rect glitch.Rect, color glitch.RGBA) {
	// style := Style{
	// 	Normal: NewSpriteStyle(sprite, color),
	// 	Hovered: NewSpriteStyle(sprite, color),
	// 	Pressed: NewSpriteStyle(sprite, color),
	// }
	// PanelExt("##_panelsprite", rect, style)
	drawSprite(rect, SpriteStyle{sprite, color, 0})
	Hovered("##_h", rect) // Just a discarded hover
}

// returns (Clicked, hovered, isdragging, dropSlot)
func DragItem(label string, rect glitch.Rect, style Style) (bool, bool, bool, bool) {
	// style := gStyle.DragItem
	mask := wmHoverable | wmDrawPanel | wmDropSlot | wmDragItem | wmDrawText

	id := getId(label)
	text := removeDedup(label)

	resp := doWidget(id, text, mask, style, rect)

	clicked := resp.Released
	hovered := global.hoverOnlyId == id
	dragging := resp.Dragging
	dropping := (resp.droppedId != invalidId)
	return clicked, hovered, dragging, dropping
}

// Returns true if we dropped the drag Item to this drag slot location
func DragSlot(label string, rect glitch.Rect, style Style) bool {
	// style := gStyle.DragSlot
	mask := wmHoverable | wmDrawPanel | wmDropSlot

	id := getId(label)
	text := removeDedup(label)

	resp := doWidget(id, text, mask, style, rect)

	return (resp.droppedId != invalidId)
}

// Clicked, Dropped
func DragSlotClickable(label string, rect glitch.Rect, style Style) (bool, bool) {
	// style := gStyle.DragSlot
	mask := wmHoverable | wmDrawPanel | wmDropSlot | wmClickable

	id := getId(label)
	text := removeDedup(label)

	resp := doWidget(id, text, mask, style, rect)

	clicked := resp.Released
	dropped := (resp.droppedId != invalidId)
	return clicked, dropped
}

func Scrollzone(idx *int, total int, hoverRect glitch.Rect) {
	val := float64(*idx)
	scrollZone(&val, 0, float64(total), 1, hoverRect)
	*idx = int(math.Round(val))
}

func Scrollbar(idx *int, total int, rect, hoverRect glitch.Rect) {
	val := float64(*idx)
	SliderV(&val, 0, float64(total), 1, rect, hoverRect)
	*idx = int(math.Round(val))
}

func ScrollbarReverse(idx *int, total int, rect, hoverRect glitch.Rect) {
	val := -float64(*idx)
	SliderV(&val, -float64(total), 0, 1, rect, hoverRect)
	*idx = -int(math.Round(val))
}

// Draws a scrollbar's empty track, with no handle or arrows, for a list that keeps its scrollbar's room while there's nothing to scroll, so that its content doesn't move as the bar comes and goes
func ScrollbarTrack(rect glitch.Rect) {
	drawSprite(rect, gStyle.ScrollbarBg.Normal)
}

// Scrolls a list of count rows, of which shown fit in view. Clamps idx into range, draws the scrollbar into rect and returns the visible rows as [start, end)
// Note: hoverRect is the region that the mouse wheel scrolls, usually the list itself. For a grid, pass rows and multiply the range by the column count
func ScrollRows(idx *int, count, shown int, rect, hoverRect glitch.Rect) (int, int) {
	return themeSlider().ScrollRows(idx, count, shown, rect, hoverRect)
}

type SliderStyle struct {
	Background Style
	Handle     Style
	Up, Down   Style
}

// The scrollbar of the current theme
func themeSlider() SliderStyle {
	return SliderStyle{
		Background: gStyle.ScrollbarBg,
		Handle:     gStyle.ScrollbarHandle,
		Up:         gStyle.ScrollbarTop,
		Down:       gStyle.ScrollbarBottom,
	}
}

// See: ScrollRows
func (s SliderStyle) ScrollRows(idx *int, count, shown int, rect, hoverRect glitch.Rect) (int, int) {
	count = max(0, count)
	shown = max(0, shown) // Note: Keeps start <= end, so the range can always slice
	val := float64(*idx)
	s.Vertical(&val, 0, float64(max(0, count-shown)), 1, rect, hoverRect)
	*idx = int(math.Round(val))
	return *idx, min(count, *idx+shown)
}

func (s SliderStyle) ScrollbarReverse(idx *int, total int, rect, hoverRect glitch.Rect) {
	val := -float64(*idx)
	s.Vertical(&val, -float64(total), 0, 1, rect, hoverRect)
	*idx = -int(math.Round(val))
}

func (s SliderStyle) Vertical(val *float64, min, max, step float64, rect, hoverRect glitch.Rect) {
	// Note: The scrollbar isn't navigable, because navigating past the end of a list scrolls it
	global.nav.skip++
	defer func() { global.nav.skip-- }()

	square := rect.SubSquare()

	buttonTop := rect.CutTop(square.H())
	buttonBot := rect.CutBottom(square.H())

	height := rect.H() - square.H()
	ratio, floatStep := sliderTrack(*val, min, max, step, height)

	// deltaY := rect.Min.Y - rect.Max.Y + square.H()
	// yPos := (ratio * deltaY) + rect.Max.Y - (square.H() / 2)

	yPos := -(ratio * height) + rect.Max.Y - (square.H() / 2)
	trackResp := clickablePanel("##vscrollbarbg", rect, s.Background)

	draggerRect := square.WithCenter(glitch.Vec2{rect.Center().X, yPos})
	draggerId := getId("##vscrollbarfg")
	if trackResp.Pressed {
		// Clicking the track hands the press to the handle, so it jumps to the cursor and keeps dragging while held
		global.activeId = draggerId
	}
	if smoothDragButtonId(draggerId, "", &draggerRect, rect, glitch.Vec2{floatStep, floatStep}, s.Handle) && height > 0 {
		y := rect.Max.Y - draggerRect.Center().Y - (square.H() / 2)

		ratio := y / height
		*val = ratio*float64(max-min) + min
	}

	topResp := ButtonFull("##vscrolltop", buttonTop, s.Up)
	if topResp.Released || topResp.Repeated {
		*val -= step
	}
	botResp := ButtonFull("##vscrollbot", buttonBot, s.Down)
	if botResp.Released || botResp.Repeated {
		*val += step
	}

	wheelId := getId("##vscrollwheel")
	_, scrollY := global.trackScroll(wheelId, rect, hoverRect)
	*val -= (scrollY * step)

	*val = clamp(min, max, *val)
	global.nav.addScrollRegion(wheelId, hoverRect, *val > min, *val < max)
}

func SliderV(val *float64, min, max, step float64, rect, hoverRect glitch.Rect) {
	themeSlider().Vertical(val, min, max, step, rect, hoverRect)
	// square := rect.SubSquare()

	// buttonTop := rect.CutTop(square.H())
	// buttonBot := rect.CutBottom(square.H())

	// delta := max - min
	// ratio := (*val - min) / delta
	// height := rect.H() - square.H()

	// // deltaY := rect.Min.Y - rect.Max.Y + square.H()
	// // yPos := (ratio * deltaY) + rect.Max.Y - (square.H() / 2)

	// yPos := -(ratio * height) + rect.Max.Y - (square.H() / 2)
	// PanelExt("##vscrollbarbg", rect, gStyle.ScrollbarBg)

	// numSteps := (delta / step)
	// floatStep := height / numSteps
	// draggerRect := square.WithCenter(glitch.Vec2{rect.Center().X, yPos})
	// if SmoothDragButton("##vscrollbarfg", &draggerRect, rect, glitch.Vec2{floatStep, floatStep}, gStyle.ScrollbarHandle) {
	// 	y := rect.Max.Y - draggerRect.Center().Y - (square.H() / 2)

	// 	ratio := y / height
	// 	*val = ratio*float64(max-min) + min
	// }

	// topResp := ButtonFull("##vscrolltop", buttonTop, gStyle.ScrollbarTop)
	// if topResp.Released || topResp.Repeated {
	// 	*val -= step
	// }
	// botResp := ButtonFull("##vscrollbot", buttonBot, gStyle.ScrollbarBottom)
	// if botResp.Released || botResp.Repeated {
	// 	*val += step
	// }

	// if HoveredNoBlock(hoverRect) || HoveredNoBlock(rect) {
	// 	_, scrollY := global.win.MouseScroll()
	// 	*val -= (scrollY * step)
	// }

	// *val = clamp(min, max, *val)
}

func SliderH(val *float64, min, max, step float64, rect, hoverRect glitch.Rect) bool {
	oldVal := *val

	// Note: The whole slider is one nav element, which Accept edits, stepping the value with Left and Right. Its parts aren't navigable: the nav can't drag the handle, and pressing the track would jump the value to its middle
	*val = clamp(min, max, *val+step*float64(NavAdjust("##hslider", rect)))
	global.nav.skip++
	defer func() { global.nav.skip-- }()

	square := rect.SubSquare()

	buttonLeft := rect.CutLeft(square.W())
	buttonRight := rect.CutRight(square.W())

	width := rect.W() - square.W()
	ratio, floatStep := sliderTrack(*val, min, max, step, width)

	xPos := (ratio * width) + rect.Min.X + (square.W() / 2)
	trackResp := clickablePanel("##hscrollbarbg", rect, gStyle.ScrollbarBg)

	draggerRect := square.WithCenter(glitch.Vec2{xPos, rect.Center().Y})
	draggerId := getId("##hscrollbarfg")
	if trackResp.Pressed {
		// Clicking the track hands the press to the handle, so it jumps to the cursor and keeps dragging while held
		global.activeId = draggerId
	}
	if smoothDragButtonId(draggerId, "", &draggerRect, rect, glitch.Vec2{floatStep, floatStep}, gStyle.ScrollbarHandle) && width > 0 {
		x := -rect.Min.X + draggerRect.Center().X - (square.W() / 2)

		ratio := x / width
		*val = (ratio * (max - min)) + min
	}

	leftResp := ButtonFull("##hscrollup", buttonLeft, gStyle.ScrollbarTop)
	if leftResp.Released || leftResp.Repeated {
		*val -= step
	}

	rightResp := ButtonFull("##hscrolldown", buttonRight, gStyle.ScrollbarBottom)
	if rightResp.Released || rightResp.Repeated {
		*val += step
	}

	// Note: Horizontal sliders ignore the mouse wheel. They usually sit inside a scrolled list (eg settings), and scrolling the list shouldn't edit whatever slider passes under the mouse

	*val = clamp(min, max, *val)

	changed := (oldVal != *val)
	return changed
}

func scrollZone(val *float64, min, max, step float64, rect glm.Rect) {
	id := getId("##scrollzone")
	_, scrollY := global.trackScroll(id, rect, rect)
	*val -= (scrollY * step)

	*val = clamp(min, max, *val)
	global.nav.addScrollRegion(id, rect, *val > min, *val < max)
}

// Note: The text input lives in textinput.go

// Returns where to put a tooltip: its pivot (ie its bottom right corner) goes on the point, so that it opens toward the middle of the screen. It opens upward, or toward the vertical middle if vertical is set
// With the mouse, the point is the pointer. While navigating, it's the corner of the focused element that faces the way the tooltip opens, so that the tooltip doesn't cover the element
func TooltipMount(vertical bool) (point, pivot glitch.Vec2) {
	point = global.pointer.pos
	towardMiddle := Bounds().Center().Sub(point)
	if towardMiddle.X < 0 {
		pivot.X = 1
	}
	if vertical && towardMiddle.Y < 0 {
		pivot.Y = 1
	}

	if rect, ok := NavFocusRect(); ok {
		point = glitch.Vec2{rect.Min.X + (1-pivot.X)*rect.W(), rect.Min.Y + (1-pivot.Y)*rect.H()}
	}
	return point, pivot
}

func Tooltip(label string, rect glitch.Rect) {
	TooltipExt(label, rect, gStyle.Tooltip)
}

// // Returns true for only the frame where the last checked elements hover was triggered
// func HoverEnter() bool {
// 	return newHover(global.cachedId)
// }

// func newHover(id eid) bool {
// 	return ((global.hoverOnlyId != id) && (global.lastHoverOnlyId == id)) ||
// 		((global.hotId != id) && (global.lastHotId == id))
// }

func TooltipExt(label string, rect glitch.Rect, style Style) {
	id := getId(label)
	text := removeDedup(label)

	resp := WidgetResp{}
	resp.hoverOnly(id, rect)

	if global.hoverOnlyId != id {
		return // Exit early if not hovered
	}

	// Note: Not vertical, because most tooltips are just single lines, and the cursor ends up blocking the text if we anchor below
	point, movement := TooltipMount(false)
	cursorRect := glm.R(0, 0, 0, 0).WithCenter(point)
	// style.Text = style.Text.Anchor(movement.Scaled(-1)).Pivot(glitch.Vec2{0.5, 0.5})
	tmpTextStyle := style.Text.Anchor(movement)

	// TODO: Panel drawing?
	resp.textRect = drawText(text, cursorRect, tmpTextStyle)

	// g.draw(tip, cursorRect, style.Normal, style.Text)
}

// Draws the text, which can have newlines and wrap (see TextStyle.WordWrap). Returns the rect that the text is drawn in
// Note: Like TextExt, the text is drawn as it is, "##" and all
func MultiText(text string, rect glitch.Rect, textStyle TextStyle) glitch.Rect {
	// style := Style{
	// 	Text: NewTextStyle().Padding(glitch.R(5, 5, 5, 5)).WordWrap(true).Anchor(glitch.Vec2{0, 1.0}),
	// 	// Text: textStyle.WordWrap(true),
	// }
	// mask := wmDrawText
	// id := getId(label)
	// doWidget(id, text, mask, style, rect)
	return drawText(text, rect, textStyle)
}

func LineGraph(rect glitch.Rect, series []glitch.Vec2, textStyle TextStyle) {
	line := global.getGraph(rect)

	line.Line(series)
	line.Axes()
	line.DrawColorMask(global.sorter, glitch.Mat4Ident, textStyle.color)

	style := Style{
		Normal: NewSpriteStyle(line, textStyle.color),
	}

	PanelExt("##_graph", rect, style)

	// global.appendUnionBounds(rect)
	// global.debugRect(rect)

	// Draw text around axes
	axes := line.GetAxes()

	textStyle.anchor = glitch.Vec2{0, 0}
	textStyle.pivot = glitch.Vec2{1, 0.5}
	drawText(fmt.Sprintf("%.2f ms", axes.Min.Y), rect, textStyle)

	textStyle.anchor = glitch.Vec2{0, 1}
	textStyle.pivot = glitch.Vec2{1, 0.5}
	drawText(fmt.Sprintf("%.2f ms", axes.Max.Y), rect, textStyle)
}
