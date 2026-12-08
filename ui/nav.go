package ui

import (
	"math"
	"time"

	"github.com/unitoftime/glitch"
)

// The ui is driven by a pointer, which is either the mouse or the nav focus
// When navigating (eg with a gamepad), the pointer sits on the focused element and the nav inputs press its buttons. So every widget (hover styles, tooltips, clicks and drag and drop) works the same way as it does with the mouse

type PointerButton uint8

const (
	PointerPrimary   PointerButton = iota // The left mouse button, or NavInput.Accept
	PointerSecondary                      // The right mouse button, or NavInput.Secondary
	pointerButtonCount
)

type pointerState struct {
	pos      glitch.Vec2
	scroll   glitch.Vec2
	down     [pointerButtonCount]bool
	pressed  [pointerButtonCount]bool
	released [pointerButtonCount]bool
	repeated [pointerButtonCount]bool
}

// The inputs that navigate the ui. Each action is triggered by any of its keys
type NavInput struct {
	Up, Down, Left, Right []glitch.Key // Move the focus to the nearest element in that direction
	Accept                []glitch.Key // Presses the focused element, like a left click
	Secondary             []glitch.Key // Like a right click
	ScrollUp, ScrollDown  []glitch.Key // Scroll the region under the pointer, like the mouse wheel. Note: Moving past the end of a list already scrolls it

	// The stick that moves the pointer freely like a mouse, for anything that isn't an element (eg panning a map). It lets go of the focus until a direction is pressed
	Cursor      glitch.GamepadStick
	CursorSpeed float64 // How fast the free pointer moves with the stick fully pushed, in ui heights per second. 0 disables the free pointer
}

// The gamepad's d-pad and left stick move the focus, A accepts, X is the secondary button, and the right stick moves the pointer freely
func DefaultNavInput() NavInput {
	return NavInput{
		Up:          []glitch.Key{glitch.GamepadDpadUp, glitch.GamepadLeftStickUp},
		Down:        []glitch.Key{glitch.GamepadDpadDown, glitch.GamepadLeftStickDown},
		Left:        []glitch.Key{glitch.GamepadDpadLeft, glitch.GamepadLeftStickLeft},
		Right:       []glitch.Key{glitch.GamepadDpadRight, glitch.GamepadLeftStickRight},
		Accept:      []glitch.Key{glitch.GamepadA},
		Secondary:   []glitch.Key{glitch.GamepadX},
		Cursor:      glitch.StickRight,
		CursorSpeed: 1.0,
	}
}

type navDir uint8

const (
	navNone navDir = iota
	navUp
	navDown
	navLeft
	navRight
)

func (d navDir) vec() glitch.Vec2 {
	switch d {
	case navUp:
		return glitch.Vec2{0, 1}
	case navDown:
		return glitch.Vec2{0, -1}
	case navLeft:
		return glitch.Vec2{-1, 0}
	case navRight:
		return glitch.Vec2{1, 0}
	}
	return glitch.Vec2{}
}

// An element drawn last frame. Candidates can take the focus, while occluders are every hoverable element, which hide the candidates on the layers beneath them
type navElement struct {
	id    eid
	rect  glitch.Rect
	layer int8
}

const (
	navMouseMoveThreshold = 2.0                    // How far the mouse must move in a frame to take the pointer back from the nav focus
	navMaxCursorStep      = 100 * time.Millisecond // The longest frame that the free pointer moves for, so that a hitch doesn't fling it across the screen
	itemDragThreshold     = 5.0                    // How far the pointer must move while pressed to start dragging a DragItem
)

type navState struct {
	enabled bool
	active  bool // True from a nav input until the mouse is used
	input   NavInput

	candidates, lastCandidates []navElement // Collected this frame, and last frame's (which navigation searches)
	occluders, lastOccluders   []navElement
	skip                       int // While above 0, elements aren't candidates (ie the parts of a scrollbar, because the nav scrolls on its own)

	focusId   eid
	focusRect glitch.Rect
	hasFocus  bool
	snap      bool // Set when navigating starts, so that the pointer snaps to the nearest element. Otherwise a pointer without a focus stays where the free pointer left it

	// After an edge scroll, the move is retried next frame in case the scroll revealed a new element (See: updateFocus)
	retryDir  navDir
	retryRect glitch.Rect

	// A drag started with Accept held stays held after Accept is let go, until Accept is pressed again to drop it
	dragLatched bool
	waitRelease bool // Set when a latched drag is dropped, so that the press that dropped it doesn't also press what is under it

	lastMouse glitch.Vec2
	lastTime  time.Time // Of the last pointer update, to move the free pointer by the frame time
}

// Enables navigating the ui with the NavInput (by default the gamepad). It is off by default
// Note: Turn it on only while the nav inputs should go to the ui (ie while a menu is open), because the nav inputs press the focused element
func SetNavEnabled(enabled bool) {
	global.nav.enabled = enabled
	if !enabled {
		global.nav.active = false
	}
}

func SetNavInput(input NavInput) {
	global.nav.input = input
}

// Returns true while the nav focus (rather than the mouse) drives the pointer
func Navigating() bool {
	return global.nav.active
}

// Moves the nav focus to the element with this label (eg the default button of a menu that just opened)
func NavFocus(label string) {
	global.nav.focusId = getIdNoBump(label)
	global.nav.hasFocus = true
}

// Returns true while the pointer button is held
func PointerDown(b PointerButton) bool {
	return global.pointer.down[b]
}

// Returns true on the frame that the pointer button is pressed
func PointerJustPressed(b PointerButton) bool {
	return global.pointer.pressed[b]
}

// Returns true on the frame that the pointer button is released
func PointerJustReleased(b PointerButton) bool {
	return global.pointer.released[b]
}

func (n *navState) addCandidate(id eid, rect glitch.Rect) {
	if !n.enabled || n.skip > 0 {
		return
	}
	n.candidates = append(n.candidates, navElement{id, rect, global.sorter.Layer()})
}

func (n *navState) addOccluder(id eid, rect glitch.Rect) {
	if !n.enabled {
		return
	}
	n.occluders = append(n.occluders, navElement{id, rect, global.sorter.Layer()})
}

func anyPressed(keys []glitch.Key) bool {
	for _, k := range keys {
		if global.win.Pressed(k) {
			return true
		}
	}
	return false
}

func anyJustPressed(keys []glitch.Key) bool {
	for _, k := range keys {
		if global.win.JustPressed(k) {
			return true
		}
	}
	return false
}

// Returns true when any key is just pressed or repeating from being held
func anyTriggered(keys []glitch.Key) bool {
	for _, k := range keys {
		if global.win.JustPressed(k) || global.win.Repeated(k) {
			return true
		}
	}
	return false
}

// Updates the pointer from the mouse or the nav focus. Called once per frame before any ui is drawn
func (g *uiGlobals) updatePointer() {
	n := &g.nav
	n.candidates, n.lastCandidates = n.lastCandidates[:0], n.candidates
	n.occluders, n.lastOccluders = n.lastOccluders[:0], n.occluders

	mX, mY := mousePosition()
	mouse := glitch.Vec2{mX, mY}
	win := g.win
	mouseUsed := mouse.Dist(n.lastMouse) > navMouseMoveThreshold ||
		win.JustPressed(glitch.MouseButtonLeft) || win.JustPressed(glitch.MouseButtonRight) || win.JustPressed(glitch.MouseButtonMiddle)
	n.lastMouse = mouse

	now := time.Now()
	dt := min(now.Sub(n.lastTime), navMaxCursorStep).Seconds()
	n.lastTime = now

	var dir navDir
	var scrollY float64
	var cursor glitch.Vec2
	if n.enabled {
		in := &n.input
		if in.CursorSpeed > 0 {
			cursor = win.GamepadStick(in.Cursor)
		}
		switch {
		case anyTriggered(in.Up):
			dir = navUp
		case anyTriggered(in.Down):
			dir = navDown
		case anyTriggered(in.Left):
			dir = navLeft
		case anyTriggered(in.Right):
			dir = navRight
		}
		if anyTriggered(in.ScrollUp) {
			scrollY++
		}
		if anyTriggered(in.ScrollDown) {
			scrollY--
		}

		if mouseUsed {
			n.active = false
		}
		if dir != navNone || scrollY != 0 || cursor != (glitch.Vec2{}) || anyJustPressed(in.Accept) || anyJustPressed(in.Secondary) {
			if !n.active {
				// Note: The input that starts navigating only picks up the focus, rather than also moving it
				n.active = true
				n.hasFocus = false
				n.snap = true
				n.waitRelease = true // Note: So that an Accept that starts navigating doesn't press what the mouse was over
				dir = navNone
				g.pointer.pos = mouse
			}
		}
	}

	last := g.pointer
	g.pointer.scroll = glitch.Vec2{}
	g.pointer.scroll.X, g.pointer.scroll.Y = win.MouseScroll()

	if !n.active {
		n.dragLatched, n.waitRelease = false, false
		g.pointer.pos = mouse
		buttons := [pointerButtonCount]glitch.Key{glitch.MouseButtonLeft, glitch.MouseButtonRight}
		for b, key := range buttons {
			g.pointer.down[b] = win.Pressed(key)
			g.pointer.pressed[b] = win.JustPressed(key)
			g.pointer.released[b] = win.JustReleased(key)
			g.pointer.repeated[b] = win.Repeated(key)
		}
		return
	}

	if cursor != (glitch.Vec2{}) {
		// Note: Scaled by the push squared, so that a small push gives fine control
		n.hasFocus, n.snap, n.retryDir = false, false, navNone
		bounds := Bounds()
		step := cursor.Scaled(cursor.Len() * n.input.CursorSpeed * bounds.H() * dt)
		pos := g.pointer.pos.Add(step)
		g.pointer.pos = glitch.Vec2{clamp(bounds.Min.X, bounds.Max.X, pos.X), clamp(bounds.Min.Y, bounds.Max.Y, pos.Y)}
	} else {
		g.pointer.scroll.Y += n.updateFocus(dir, g.pointer.pos)
		if n.hasFocus {
			g.pointer.pos = n.focusRect.Center()
		}
	}
	g.pointer.scroll.Y += scrollY

	g.pointer.down[PointerPrimary] = n.primaryDown(g.dragId != invalidId)
	g.pointer.down[PointerSecondary] = anyPressed(n.input.Secondary)
	for b := range g.pointer.down {
		g.pointer.pressed[b] = g.pointer.down[b] && !last.down[b]
		g.pointer.released[b] = !g.pointer.down[b] && last.down[b]
	}
	g.pointer.repeated[PointerPrimary] = g.pointer.down[PointerPrimary] && anyTriggered(n.input.Accept) && !g.pointer.pressed[PointerPrimary]
	g.pointer.repeated[PointerSecondary] = g.pointer.down[PointerSecondary] && anyTriggered(n.input.Secondary) && !g.pointer.pressed[PointerSecondary]
}

// Returns whether Accept holds the primary pointer button, latching it through a drag (See: navState.dragLatched)
func (n *navState) primaryDown(dragging bool) bool {
	held := anyPressed(n.input.Accept)
	switch {
	case n.waitRelease:
		n.waitRelease = held
		return false
	case dragging && n.dragLatched:
		if anyJustPressed(n.input.Accept) {
			n.dragLatched = false
			n.waitRelease = true
			return false
		}
		return true
	case dragging:
		n.dragLatched = !held
		return true
	}
	n.dragLatched = false
	return held
}

// Keeps the focus on a visible element, and moves it in the direction. Returns the amount to scroll, for a move past the edge of a scrolled list
func (n *navState) updateFocus(dir navDir, pointer glitch.Vec2) float64 {
	if n.hasFocus {
		if c, ok := n.find(n.focusId); ok && !n.occluded(c) {
			n.focusRect = c.rect
		} else {
			// Note: The focus was closed, scrolled away or covered (ie by a popup), so it moves to the nearest element that can be seen
			n.hasFocus = n.focusNearest(n.focusRect.Center())
		}
	}
	if !n.hasFocus {
		n.retryDir = navNone
		if dir != navNone {
			// Note: Moves from where the free pointer was left, as if it were a tiny element
			n.focusId = invalidId
			n.focusRect = glitch.Rect{Min: pointer, Max: pointer}
			n.hasFocus = n.move(dir)
		}
		if !n.hasFocus && (dir != navNone || n.snap) {
			n.hasFocus = n.focusNearest(pointer)
		}
		n.snap = false
		return 0
	}

	if n.retryDir != navNone {
		// Note: Only retry if the focused element moved with the scroll. If it stayed put, then the list's elements are positional and the scroll already moved the focus onto the next item
		if dir == navNone && n.focusRect.Center() != n.retryRect.Center() {
			dir = n.retryDir
		}
		n.retryDir = navNone
		if dir == navNone {
			return 0
		}
		n.move(dir)
		return 0
	}

	if dir == navNone || n.move(dir) {
		return 0
	}

	// Note: Nothing is further that way, so scroll the list under the focus (which may reveal more elements)
	switch dir {
	case navUp:
		n.retryDir, n.retryRect = dir, n.focusRect
		return 1
	case navDown:
		n.retryDir, n.retryRect = dir, n.focusRect
		return -1
	}
	return 0
}

func (n *navState) find(id eid) (navElement, bool) {
	for _, c := range n.lastCandidates {
		if c.id == id {
			return c, true
		}
	}
	return navElement{}, false
}

// Returns true if an element on a layer above covers the center of the candidate
// Note: Lower layer numbers are drawn on top
func (n *navState) occluded(c navElement) bool {
	center := c.rect.Center()
	for _, o := range n.lastOccluders {
		if o.layer < c.layer && o.rect.Contains(center) {
			return true
		}
	}
	return false
}

// Focuses the visible candidate nearest to the point. Returns false if there are none
func (n *navState) focusNearest(point glitch.Vec2) bool {
	best, bestDist := -1, math.Inf(1)
	for i, c := range n.lastCandidates {
		dist := c.rect.Center().DistSq(point)
		if dist < bestDist && !n.occluded(c) {
			best, bestDist = i, dist
		}
	}
	if best < 0 {
		return false
	}
	n.focusId = n.lastCandidates[best].id
	n.focusRect = n.lastCandidates[best].rect
	return true
}

// Moves the focus to the best visible candidate in the direction. Returns false if there isn't one
func (n *navState) move(dir navDir) bool {
	d := dir.vec()
	best, bestScore := -1, math.Inf(1)
	for i, c := range n.lastCandidates {
		if c.id == n.focusId {
			continue
		}
		score, ok := navScore(n.focusRect, c.rect, d)
		if ok && score < bestScore && !n.occluded(c) {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return false
	}
	n.focusId = n.lastCandidates[best].id
	n.focusRect = n.lastCandidates[best].rect
	return true
}

// Scores how good of a move it is from one rect to another in the direction. Lower is better. Returns false if the rect isn't in that direction
// Note: Rects that share a row (or column) with the focus are strongly preferred, so that moving through a grid stays in its row
func navScore(from, to glitch.Rect, dir glitch.Vec2) (float64, bool) {
	delta := to.Center().Sub(from.Center())
	along := delta.Dot(dir)
	if along < 1 {
		return 0, false
	}
	perp := math.Abs(delta.Dot(glitch.Vec2{-dir.Y, dir.X}))

	var shared bool
	if dir.X != 0 {
		shared = from.Min.Y < to.Max.Y && to.Min.Y < from.Max.Y
	} else {
		shared = from.Min.X < to.Max.X && to.Min.X < from.Max.X
	}
	if shared {
		return along + perp*0.25, true
	}
	return along + perp*2, true
}
