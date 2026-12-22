package ui

import (
	"math"

	"github.com/unitoftime/flow/glm"
	"github.com/unitoftime/glitch"
	"github.com/unitoftime/glitch/graph"
)

type Drawer interface {
	RectDraw(glitch.BatchTarget, glitch.Rect)
	RectDrawColorMask(glitch.BatchTarget, glitch.Rect, glitch.RGBA)
	DrawColorMask(glitch.BatchTarget, glm.Mat4, glitch.RGBA)
	Bounds() glm.Rect
}

func Bounds() glitch.Rect {
	bounds := global.camera.Bounds()
	bounds.Min = global.camera.Unproject(bounds.Min.Vec3()).Vec2()
	bounds.Max = global.camera.Unproject(bounds.Max.Vec3()).Vec2()
	return bounds
}

// TODO:
// 1. Would be nice to have per-state styles that include text rendering style (rather than one global)
// 2. Some default style that "just works" and renders flat geometry
// 3. Mousechecks should happen based on active/hot and not bounds checks
// 4. Better interface for overriding styles: maybe variadic configs? Maybe push/pop? Maybe just really nice builder functions?
// 5. How to do layer swiching? As style override?
// 6. Ability to do WorldSpaceUI (maybe not interactable?)?
func Initialize(win *glitch.Window, camera *glitch.CameraOrtho, atlas *glitch.Atlas, sorter *glitch.Sorter) {
	global.win = win
	global.camera = camera
	global.atlas = atlas
	global.sorter = sorter

	// Note: Cached text is built with the atlas it was created from, so drop it in case the atlas changed
	clear(global.textCache)
	clear(global.lastTextCache)
	global.freeText = global.freeText[:0]
	global.geomDraw = glitch.NewGeomDraw()
	global.geomDraw.SetColor(glitch.RGBA{1.0, 0, 0, 1.0})
	global.debugMesh = glitch.NewMesh()

	global.layout = Layout{
		Type:   CutTop,
		Bounds: win.Bounds(),
	}

	// // Setup Default styles
	// gStyle.textStyle = NewTextStyle().Autofit(true).Padding(glitch.R(5, 5, 5, 5))
	defaultTextStyle := NewTextStyle().Autofit(true).Padding(glm.R(5, 5, 5, 5))

	whiteTexture := glitch.WhiteTexture()
	whiteSquare := glitch.NewSprite(whiteTexture, whiteTexture.Bounds())

	grey := make([]glitch.RGBA, 16)
	for i := range grey {
		val := uint8(i * 0x11)
		grey[i] = glm.FromUint8(val, val, val, 0xff)
	}

	gStyle.Button = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[6]),
		Hovered: NewSpriteStyle(whiteSquare, grey[7]),
		Pressed: NewSpriteStyle(whiteSquare, grey[8]),
		Text:    defaultTextStyle,
	}

	gStyle.Panel = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[3]),
		Hovered: NewSpriteStyle(whiteSquare, grey[3]),
		Pressed: NewSpriteStyle(whiteSquare, grey[3]),
		Text:    defaultTextStyle,
	}

	gStyle.DragSlot = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[2]),
		Hovered: NewSpriteStyle(whiteSquare, grey[2]),
		Pressed: NewSpriteStyle(whiteSquare, grey[2]),
		Text:    defaultTextStyle,
	}

	gStyle.DragItem = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[9]),
		Hovered: NewSpriteStyle(whiteSquare, grey[9]),
		Pressed: NewSpriteStyle(whiteSquare, grey[9]),
		Text:    defaultTextStyle,
	}

	gStyle.ScrollbarBottom = gStyle.Button
	gStyle.ScrollbarTop = gStyle.Button
	gStyle.ScrollbarHandle = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[7]),
		Hovered: NewSpriteStyle(whiteSquare, grey[8]),
		Pressed: NewSpriteStyle(whiteSquare, grey[9]),
		Text:    defaultTextStyle,
	}
	gStyle.ScrollbarBg = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[2]),
		Hovered: NewSpriteStyle(whiteSquare, grey[2]),
		Pressed: NewSpriteStyle(whiteSquare, grey[2]),
		Text:    defaultTextStyle,
	}

	gStyle.CheckboxTrue = gStyle.Button
	gStyle.CheckboxFalse = gStyle.Button

	gStyle.TextInputPanel = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[2]),
		Hovered: NewSpriteStyle(whiteSquare, grey[2]),
		Pressed: NewSpriteStyle(whiteSquare, grey[2]),
		Text:    defaultTextStyle,
	}
	gStyle.TextCursor = Style{
		Normal:  NewSpriteStyle(whiteSquare, grey[15]),
		Hovered: NewSpriteStyle(whiteSquare, grey[15]),
		Pressed: NewSpriteStyle(whiteSquare, grey[15]),
		Text:    defaultTextStyle,
	}

	gDebug = defaultDebugTheme(whiteSquare, grey)

	gStyle.Tooltip = Style{
		// Draw no backgrounds
		// Normal:  NewSpriteStyle(whiteSquare, grey[15]),
		// Hovered: NewSpriteStyle(whiteSquare, grey[15]),
		// Pressed: NewSpriteStyle(whiteSquare, grey[15]),
		Text: NewTextStyle().Autofit(false),
	}

}

type uiGlobals struct {
	mouseCaught          bool
	mouseCaughtLastFrame bool
	hudScale             float64
	fontScale            float64

	// For global interface
	win    *glitch.Window
	camera *glitch.CameraOrtho
	atlas  *glitch.Atlas
	sorter *glitch.Sorter

	debug bool

	layout Layout

	geomDraw  *glitch.GeomDraw
	debugMesh *glitch.Mesh

	allBounds               []glitch.Rect
	unionBoundsSet          bool
	unionBounds             glitch.Rect // A union of all drawn object's bounds
	mouseDownPos            glitch.Vec2 // Where the pointer was when a DragItem was pressed, to tell a click from a drag
	pointer                 pointerState
	nav                     navState
	graphBuffer             []*graph.Graph
	currentGraphBufferIndex int

	// Text is cached by its content (See: getText), so it only regenerates when it changes, regardless of draw order
	textCache     map[textKey]*glitch.Text // Text used this frame
	lastTextCache map[textKey]*glitch.Text // Text used last frame, and not yet this frame
	freeText      []*glitch.Text           // Text that went a frame without being used, ready to be reused

	drawDraggedDrawers bool // Indicates that we should internally draw dragged objects on the mouse
	dragItemLayer      int8

	// lastRect glitch.Rect

	// New Way
	hotId        eid  // The element id that you are hovering over or about to interact with
	downId       eid  // The element id that you have selected or are holding down on
	activeId     eid  // The element id that the mouse is holding (a pressed button, a dragged handle or item)
	lastHotId    eid  // HotId being collected this frame, used as the hotId of the next frame
	lastHotLayer int8 // The layer of lastHotId

	// Note: Kept apart from activeId, so that pressing a button doesn't take the keyboard away from a text input
	focusId   eid  // The element id that has the keyboard (a text input)
	focusSeen bool // Set when the focused element is drawn. The focus ends if its element isn't drawn for a frame (See: Clear)

	// Note: This is for strictly hover zones: Things like tooltips that you dont want blocking actual interactive things like buttons
	hoverOnlyId        eid  // The element that you are currently hovering
	lastHoverOnlyId    eid  // HoverId from the last frame
	lastHoverOnlyLayer int8 // The layer of lastHoverOnlyId

	// The scroll region that gets the mouse wheel. Only one region takes it, so nested regions don't both scroll
	scrollId        eid
	lastScrollId    eid // The scroll region being collected this frame, used as the scrollId of the next frame
	lastScrollLayer int8
	lastScrollArea  float64

	stopDragging bool
	dragData     any
	dragId       eid  // The element that is being dragged. Only DragItems set this, so that only real drags can be dropped
	dragSeen     bool // Set when the dragged element is drawn. A drag ends if its element isn't drawn for a frame (See: Clear)

	// cachedId eid

	edit       textEdit   // The editing state of the text input that has the keyboard, see textinput.go
	textLayout textLayout // Note: Reused by every text input, so that laying one out doesn't allocate

	// elementsRev map[eid]string
	dedup map[uint64]uint32 // Counts the uses of each id this frame, so duplicate labels get unique ids

	stackIndex int // Indicates the next stack index for pushing
	idStack    [][]byte
}

var global = uiGlobals{
	hudScale:  1.0,
	fontScale: 1.0,

	lastHotLayer:       math.MaxInt8,
	lastHoverOnlyLayer: math.MaxInt8,
	lastScrollLayer:    math.MaxInt8,
	lastScrollArea:     math.Inf(1),

	drawDraggedDrawers: true,

	nav: navState{
		input:  DefaultNavInput(),
		groups: NavGroupAll,
	},

	unionBoundsSet: false,
	allBounds:      make([]glitch.Rect, 0),
	debug:          false,
	// color: glitch.RGBA{1, 1, 1, 1},
	graphBuffer:   make([]*graph.Graph, 0),
	textCache:     make(map[textKey]*glitch.Text),
	lastTextCache: make(map[textKey]*glitch.Text),

	// For global interface
	// elementsRev: make(map[eid]string),
	dedup: make(map[uint64]uint32),
}

func SetHudScale(scale float64) {
	global.hudScale = scale
}

func SetFontScale(scale float64) {
	global.fontScale = scale
}

func DrawDraggedObjects(val bool) {
	global.drawDraggedDrawers = val
}

func SetDragItemLayer(layer int8) {
	global.dragItemLayer = layer
}

func SetDebug(val bool) {
	global.debug = val
}

func Debug() bool {
	return global.debug
}

func SetLayer(layer int8) {
	global.sorter.SetLayer(layer)
}

func Layer() int8 {
	return global.sorter.Layer()
}

func SetDragData(data any) {
	global.dragData = data
}
func DragData() any {
	return global.dragData
}

// Returns true while a DragItem is being dragged
func Dragging() bool {
	return global.dragId != invalidId
}

// Ends the drag without dropping it anywhere (ie when the player cancels it). No DragSlot reports a drop, and the DragItem stops reporting that it is dragging
func CancelDrag() {
	if global.dragId == invalidId {
		return
	}
	if global.activeId == global.dragId {
		global.activeId = invalidId
	}
	global.dragId = invalidId
	global.dragData = nil
	global.nav.dragLatched = false
}

// Moves the cursor of the text input that has the keyboard to the byte index, and clears its selection
func SetCursorPos(pos int) {
	global.edit.cursor = pos
	global.edit.anchor = pos
}

func CursorPos() int {
	return global.edit.cursor
}

// func LastRect() glitch.Rect {
// 	return global.lastRect
// }

// Must be called every frame before any UI draws happen
// TODO - This is hard to remember to do
func Clear() {
	global.mouseCaughtLastFrame = global.mouseCaught
	global.mouseCaught = false

	// If the pointer was already up last frame, then a press that is still set belongs to an element that wasn't drawn to take the release (eg its panel was closed while it was held). So forget it, otherwise the element would start a drag with nothing held once it's drawn again
	// Note: Must run before the pointer updates, because the element takes its release while drawing the frame that the pointer goes up
	if !global.pointer.down[PointerPrimary] {
		global.downId = invalidId
	}

	global.updatePointer()

	global.debugMesh.Draw(global.sorter, glitch.Mat4Ident) // TODO: Its a little weird to draw this on the clear. but it should technically work
	global.debugMesh.Clear()

	// Text that went all of last frame without being used is freed for reuse. Then this frame's text becomes last frame's
	for _, text := range global.lastTextCache {
		global.freeText = append(global.freeText, text)
	}
	clear(global.lastTextCache)
	global.textCache, global.lastTextCache = global.lastTextCache, global.textCache

	global.currentGraphBufferIndex = 0

	global.unionBoundsSet = false
	global.allBounds = global.allBounds[:0]

	// New
	global.hotId = global.lastHotId
	global.lastHotId = invalidId
	global.lastHotLayer = math.MaxInt8

	global.hoverOnlyId = global.lastHoverOnlyId
	global.lastHoverOnlyId = invalidId
	global.lastHoverOnlyLayer = math.MaxInt8

	global.scrollId = global.lastScrollId
	global.lastScrollId = invalidId
	global.lastScrollLayer = math.MaxInt8
	global.lastScrollArea = math.Inf(1)

	// If the focused element wasn't drawn last frame (eg its panel was closed), then it loses the keyboard
	if !global.focusSeen {
		global.focusId = invalidId
	}
	global.focusSeen = false

	clearDebug()

	// If the dragged element wasn't drawn last frame (eg its panel was closed mid-drag), then end the drag once it's let go
	// Note: Not while it's still held, because a scroll view only draws what's in view. So scrolling the dragged element out of view would drop it. A drop slot under the pointer still takes the drag when it's let go
	if global.dragId != invalidId && !global.dragSeen && !global.pointer.down[PointerPrimary] {
		global.stopDragging = true
	}
	global.dragSeen = false

	if global.stopDragging {
		global.stopDragging = false
		// Note: Only clear the active element if it is the drag, so that ending a drag doesn't release something else
		if global.dragId != invalidId && global.activeId == global.dragId {
			global.activeId = invalidId
		}
		global.dragId = invalidId
		global.dragData = nil
	}

	clear(global.dedup)
	global.stackIndex = 0 // Note: Prevents an unmatched PushId from changing ids in every later frame
}

func Update() {
	global.sorter.Draw(global.win) // TODO: could have a SetTarget instead of using win.
	// Clear()

	// global.layout.Reset()
}

// Returns true if the rect contains the point
func mouseCheck(rect glitch.Rect, point glitch.Vec2) bool {
	// if global.mouseCaught {
	// 	return false
	// }
	if global.pointer.pending {
		return false // Note: The pointer isn't anywhere yet (See: pointerState.pending)
	}
	if rect.Contains(point) {
		global.mouseCaught = true
		return true
	}
	return false
}

func Contains(point glitch.Vec2) bool {
	return global.mouseCaught
}

// Returns true if the mouse is captured by a group
func MouseCaptured() bool {
	// TODO: Would this be better if I just check the hot/active eid's and see if they are set? if they are set then clearly we are interacting or hovering something?
	// return global.mouseCaught
	return global.mouseCaughtLastFrame
}

// Note: Hover goes to the topmost layer under the mouse (the lowest layer number, because the sorter draws layer 0 last). Within a layer, the last element drawn wins
func (g *uiGlobals) trackHoverOnly(id eid, rect glitch.Rect) {
	if mouseCheck(rect, g.pointer.pos) {
		layer := g.sorter.Layer()
		if layer <= g.lastHoverOnlyLayer {
			g.lastHoverOnlyId = id
			g.lastHoverOnlyLayer = layer
		}
	}
}

func (g *uiGlobals) trackHover(id eid, rect glitch.Rect) {
	g.nav.addOccluder(id, rect)
	if mouseCheck(rect, g.pointer.pos) {
		layer := g.sorter.Layer()
		if layer <= g.lastHotLayer {
			g.lastHotId = id
			g.lastHotLayer = layer
		}
		if layer <= g.lastHoverOnlyLayer {
			g.lastHoverOnlyId = id // TODO: Is this always right? when would it not be?
			g.lastHoverOnlyLayer = layer
		}
	}
}

// Registers a scroll region made of two rects (eg a scrollbar and the list it scrolls) and returns the wheel's scroll if this region owns it
// Note: The wheel goes to the topmost layer, then the smallest rect under the mouse, so an inner region takes it from the region it sits inside regardless of draw order
func (g *uiGlobals) trackScroll(id eid, rect, hoverRect glitch.Rect) (float64, float64) {
	g.scrollCandidate(id, rect)
	g.scrollCandidate(id, hoverRect)

	if g.scrollId != id {
		return 0, 0
	}
	return g.pointer.scroll.X, g.pointer.scroll.Y
}

func (g *uiGlobals) scrollCandidate(id eid, rect glitch.Rect) {
	if !mouseCheck(rect, g.pointer.pos) {
		return
	}
	layer := g.sorter.Layer()
	area := rect.W() * rect.H()
	if layer < g.lastScrollLayer || (layer == g.lastScrollLayer && area <= g.lastScrollArea) {
		g.lastScrollId = id
		g.lastScrollLayer = layer
		g.lastScrollArea = area
	}
}

// Gives the keyboard to the element with this label. Call it under the same PushIds that the element is drawn in
// Note: The cursor goes to the end of the text, see SetCursorPos to put it somewhere else
// Note: Focusing the element that already has the keyboard keeps its cursor and selection, because some callers (ie a chat box) focus their input every frame
func Focus(label string) {
	id := getIdNoBump(label)
	if global.focusId == id {
		global.focusSeen = true
		return
	}
	global.beginEdit(id, math.MaxInt)
}

// Takes the keyboard away from whatever element has it
func ClearFocus() {
	global.focusId = invalidId
}

// Returns true if an element (eg a text input or an open dropdown) has the keyboard, so keybinds shouldn't fire
func KeyboardCaptured() bool {
	return global.focusId != invalidId || dbg.popupId != invalidId
}

// Returns true if the element with this label has the keyboard. Call it under the same PushIds that the element is drawn in
func HasFocus(label string) bool {
	return global.focusId != invalidId && global.focusId == getIdNoBump(label)
}

// Returns true while a drag that started in a text input is selecting its text, so the drag shouldn't also do something else (ie pan a camera)
func TextSelecting() bool {
	return global.edit.dragging && global.focusId == global.edit.id
}

// Returns the pointer position with respect to the ui camera. This is the mouse, or the nav focus while navigating (See: Navigating)
func MousePosition() (float64, float64) {
	if global.nav.active {
		return global.pointer.pos.X, global.pointer.pos.Y
	}
	return mousePosition()
}

// Returns the mouse position with respect to the ui camera
func mousePosition() (float64, float64) {
	// // x, y := g.win.MousePosition()
	// // worldSpaceMouse := g.camera.Unproject(glitch.Vec3{x, y, 0})
	// // return worldSpaceMouse[0], worldSpaceMouse[1]

	// // 1. Get mouse position in window bounds
	// // 2. Convert to (0, 1) ratios
	// // 3. Convert back to group camera bounds
	// x, y := g.win.MousePosition()
	// // winSpacePos := g.camera.Unproject(glitch.Vec3{x, y, 0}) // TODO: Is this right? Or does it just not matter because my camera is identity?
	// winSpacePos := glitch.Vec2{x, y}
	// winBounds := g.win.Bounds()
	// normBoundsX := winSpacePos.X / winBounds.W()
	// normBoundsY := winSpacePos.Y / winBounds.H()

	// uiBounds := g.Bounds()
	// uiPosX := normBoundsX * uiBounds.W()
	// uiPosY := normBoundsY * uiBounds.H()

	// return uiPosX, uiPosY

	// // TODO: I think I need to do this if I ever have a scaling camera
	// // unprojPos := g.camera.Project(glitch.Vec3{uiPosX, uiPosY})
	// // return unprojPos.X, unprojPos.Y

	x, y := global.win.MousePosition()
	worldSpaceMouse := global.camera.Unproject(glitch.Vec3{x, y, 0})
	return worldSpaceMouse.X, worldSpaceMouse.Y
}

// Everything that determines a ui text's mesh. Text with the same key can share the same cached glitch.Text
// Note: The color isn't included because it is applied when drawing
type textKey struct {
	str       string
	atlas     *glitch.Atlas
	fontScale float64
	shadow    glitch.Vec2
	wordWrap  bool
	wrapWidth float64 // Note: Only the width affects the mesh (and only when wrapping), so moving text doesn't regenerate it
}

// Returns the text for the string, with its mesh built. Text is cached by content, so unchanged text isn't regenerated
// Note: The same text may be returned multiple times in a frame, so callers must not modify it
// TODO: I used to pass the style scale into the text here, but it never quite lined up right. so I just scale later now
func (g *uiGlobals) getText(str string, style TextStyle, bounds glitch.Rect) *glitch.Text {
	wrapBounds := bounds.Scaled(1.0 / (style.scale)) // TODO: a bit hacky
	key := textKey{
		str:       str,
		atlas:     g.atlas,
		fontScale: g.fontScale,
		shadow:    style.shadow,
		wordWrap:  style.wordWrap,
	}
	if style.wordWrap {
		key.wrapWidth = wrapBounds.W()
	}

	// Already used this frame
	if text, ok := g.textCache[key]; ok {
		return text
	}

	// Used last frame, so its mesh is already built
	text, ok := g.lastTextCache[key]
	if ok {
		delete(g.lastTextCache, key)
	} else {
		text = g.newText()
		text.SetShadow(style.shadow)
		text.SetWordWrap(style.wordWrap, wrapBounds)
		text.SetScale(g.fontScale)
		text.Set(str)
	}

	g.textCache[key] = text
	return text
}

// Returns a text to build into, reusing a freed one if possible
func (g *uiGlobals) newText() *glitch.Text {
	if n := len(g.freeText); n > 0 {
		text := g.freeText[n-1]
		g.freeText[n-1] = nil
		g.freeText = g.freeText[:n-1]
		return text
	}
	return g.atlas.Text("", g.fontScale)
}

// TODO: cache based on label for more precision?
func (g *uiGlobals) getGraph(bounds glitch.Rect) *graph.Graph {
	if g.currentGraphBufferIndex >= len(g.graphBuffer) {
		g.graphBuffer = append(g.graphBuffer, graph.NewGraph(bounds))
	}

	idx := g.currentGraphBufferIndex
	g.currentGraphBufferIndex++
	g.graphBuffer[idx].Clear()
	g.graphBuffer[idx].SetBounds(bounds)
	return g.graphBuffer[idx]
}
