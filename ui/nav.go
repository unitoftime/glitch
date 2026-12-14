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
	pending  bool // While navigating, the pointer waits for the focus to snap onto an element (ie on the frame that navigating starts, before any element is collected), so it isn't over anything yet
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
	Back                  []glitch.Key // Ends an edit, like Accept does (See: NavAdjust)
	ScrollUp, ScrollDown  []glitch.Key // Scroll the region under the pointer, like the mouse wheel. Note: Moving past the end of a list already scrolls it

	// The stick that moves the pointer freely like a mouse, for anything that isn't an element (eg panning a map). It lets go of the focus until a direction is pressed
	Cursor      glitch.GamepadStick
	CursorSpeed float64 // How fast the free pointer moves with the stick fully pushed, in ui heights per second. 0 disables the free pointer
}

// The gamepad's d-pad and left stick move the focus, A accepts, X is the secondary button, B ends an edit, and the right stick moves the pointer freely
func DefaultNavInput() NavInput {
	return NavInput{
		Up:          []glitch.Key{glitch.GamepadDpadUp, glitch.GamepadLeftStickUp},
		Down:        []glitch.Key{glitch.GamepadDpadDown, glitch.GamepadLeftStickDown},
		Left:        []glitch.Key{glitch.GamepadDpadLeft, glitch.GamepadLeftStickLeft},
		Right:       []glitch.Key{glitch.GamepadDpadRight, glitch.GamepadLeftStickRight},
		Accept:      []glitch.Key{glitch.GamepadA},
		Secondary:   []glitch.Key{glitch.GamepadX},
		Back:        []glitch.Key{glitch.GamepadB},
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
	id      eid
	rect    glitch.Rect
	layer   int8
	adjusts bool // Accept edits it, rather than pressing it (See: NavAdjust)
	scrolls bool // A scrolled list's stop, which has nothing to press. Moving up or down scrolls the list (See: navState.addListStops)
}

const (
	navMaxCursorStep  = 100 * time.Millisecond // The longest frame that the free pointer moves for, so that a hitch doesn't fling it across the screen
	itemDragThreshold = 5.0                    // How far the pointer must move while pressed to start dragging a DragItem
)

// A scrolled list drawn last frame, and which ways it can still scroll (See: navState.updateFocus)
type navScrollRegion struct {
	id       eid
	rect     glitch.Rect
	layer    int8
	up, down bool
	stop     bool // In the groups that can be focused, so it is a stop while nothing in it is (See: navState.addListStops)
}

// A set of elements that navigation can be limited to. A bit per group, so that a set of groups is their union (See: SetNavGroups)
type NavGroup uint32

const (
	NavGroupNone    NavGroup = 0 // Elements drawn in no group are never focused (ie a drop zone that covers the screen)
	NavGroupDefault NavGroup = 1 // The group of elements drawn outside of PushNavGroup
	NavGroupAll              = ^NavGroup(0)
)

type navState struct {
	enabled    bool
	groups     NavGroup   // The groups whose elements can be focused
	lastGroups NavGroup   // As of the last pointer update, to start the focus over when the groups change
	groupStack []NavGroup // The groups pushed while drawing. Elements belong to the top one
	wasEnabled bool       // As of the last pointer update, to start navigating when the ui is enabled while the gamepad is in use
	active     bool       // True from a nav input until the mouse is used
	input      NavInput

	candidates, lastCandidates []navElement // Collected this frame, and last frame's (which navigation searches)
	occluders, lastOccluders   []navElement
	skip                       int // While above 0, elements aren't candidates (ie the parts of a scrollbar, because the nav scrolls on its own)
	regions, lastRegions       []navScrollRegion

	focusId   eid
	focusRect glitch.Rect
	hasFocus  bool
	snap      bool        // Set when navigating starts, so that the pointer snaps to the nearest element. Otherwise a pointer without a focus stays where the free pointer left it
	snapIn    glitch.Rect // Where the snap looks first, for the start asked for (See: NavFocusNear). Empty for anywhere

	lastAdded eid // The element added last, for NavFocusedLast

	routes, lastRoutes navRoutes // Set by NavRoute this frame, and last frame

	focusNear    glitch.Vec2 // Requested by NavFocusNear, for the next pointer update
	focusNearIn  glitch.Rect
	hasFocusNear bool

	start, lastStart       glitch.Vec2 // Offered by NavOfferStart this frame, and last frame
	startIn, lastStartIn   glitch.Rect
	hasStart, lastHasStart bool
	fromMiddle             bool // The snap starts from the middle of the screen, so an offered start replaces it

	hold     bool // Requested by NavHold, for the next pointer update
	editing  bool // The focused element is being edited (See: NavAdjust)
	adjust   int  // The step that Left or Right gives the edited element this frame
	tookBack bool // Back ended an edit this frame (See: NavTookBack)

	// After an edge scroll, the move is retried next frame in case the scroll revealed a new element (See: updateFocus)
	retryDir  navDir
	retryRect glitch.Rect

	// A drag started with Accept held stays held after Accept is let go, until Accept is pressed again to drop it
	dragLatched bool
	waitRelease bool // Set when a latched drag is dropped, so that the press that dropped it doesn't also press what is under it

	lastTime time.Time // Of the last pointer update, to move the free pointer by the frame time
}

// Enables navigating the ui with the NavInput (by default the gamepad). It is off by default
// Note: Turn it on only while the nav inputs should go to the ui (ie while a menu is open), because the nav inputs press the focused element
// Note: If the gamepad was the last input device used, navigating starts as soon as it is enabled, so a menu opened with the gamepad is focused right away
func SetNavEnabled(enabled bool) {
	global.nav.enabled = enabled
	if !enabled {
		global.nav.active = false
	}
}

func SetNavInput(input NavInput) {
	global.nav.input = input
}

// Limits the focus to the elements of these groups. All groups by default
func SetNavGroups(groups NavGroup) {
	global.nav.groups = groups
}

// Elements drawn until PopNavGroup belong to the group
func PushNavGroup(group NavGroup) {
	global.nav.groupStack = append(global.nav.groupStack, group)
}

func PopNavGroup() {
	n := &global.nav
	n.groupStack = n.groupStack[:len(n.groupStack)-1]
}

func (n *navState) group() NavGroup {
	if len(n.groupStack) == 0 {
		return NavGroupDefault
	}
	return n.groupStack[len(n.groupStack)-1]
}

// Moves the nav focus to the element nearest the point, as of the next frame (ie the first slot of a panel that just took the focus)
// within limits it to the elements inside of it (ie a menu's page, rather than the buttons beside it), waiting while there are none. Empty for anywhere
// Note: This works on the frame that navigating is enabled, before any element has been collected. It does nothing if the mouse has the pointer
func NavFocusNear(point glitch.Vec2, within glitch.Rect) {
	global.nav.focusNear = point
	global.nav.focusNearIn = within
	global.nav.hasFocusNear = true
}

// Offers where the focus starts when a menu opens with the gamepad (ie the menu's first slot), rather than at the element nearest the middle of the screen. Call it every frame that the menu is drawn. within is as for NavFocusNear
// Note: NavFocusNear wins over it
func NavOfferStart(point glitch.Vec2, within glitch.Rect) {
	global.nav.start = point
	global.nav.startIn = within
	global.nav.hasStart = true
}

// Returns true while the nav focus (rather than the mouse) drives the pointer
// Returns true if the element drawn last has the nav focus. Unlike comparing NavFocusRect with its rect, this holds while the element moves (ie in a view that pans)
func NavFocusedLast() bool {
	n := &global.nav
	return n.active && n.hasFocus && n.lastAdded == n.focusId
}

// Where the d-pad moves the focus from the focused element in a direction (one of NavRouteDirs), for elements that aren't laid out in rows and columns (ie a tree, whose moves follow its links). The move goes to the element nearest the point, which can be the focused element itself (ie so that left and right step its value instead, see NavFocusedLast)
// Call it every frame, while drawing. It applies to the element that has the focus as of this frame, on the next move. A direction without a route moves as usual
func NavRoute(dir, to glitch.Vec2) {
	n := &global.nav
	if !n.active || !n.hasFocus {
		return
	}
	for d := navUp; d <= navRight; d++ {
		if d.vec() == dir {
			n.routes.from = n.focusId
			n.routes.to[d-navUp] = to
			n.routes.has[d-navUp] = true
		}
	}
}

// The directions that NavRoute takes: up, down, left and right
var NavRouteDirs = [4]glitch.Vec2{navUp.vec(), navDown.vec(), navLeft.vec(), navRight.vec()}

type navRoutes struct {
	from eid
	to   [4]glitch.Vec2 // Indexed by navDir - navUp
	has  [4]bool
}

func Navigating() bool {
	return global.nav.active
}

// Returns the rect of the element that the nav focus is on, as of the last frame. False if nothing is focused, or if not navigating
// Useful for keeping the focus in view (ie panning a view to follow it)
func NavFocusRect() (glitch.Rect, bool) {
	n := &global.nav
	if !n.active || !n.hasFocus {
		return glitch.Rect{}, false
	}
	return n.focusRect, true
}

// Returns the pointer's scroll this frame: the mouse wheel, or the nav's scrolling while navigating
func PointerScroll() (float64, float64) {
	return global.pointer.scroll.X, global.pointer.scroll.Y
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

// Makes the rect a single nav element whose value is edited, rather than pressed (ie a slider). Accept starts editing it, and Accept or Back ends the edit. While it is edited, Left and Right step its value, and the focus can't move off of it. Returns the step this frame: -1, 0 or 1, repeating while held
// Note: Its parts (ie the arrow buttons) shouldn't be focused on their own, so draw them in NavGroupNone
// Note: Accept never presses what is under the pointer while it is focused, because the pointer sits on its middle (ie the slider's track, which would jump the value there)
func NavAdjust(label string, rect glitch.Rect) int {
	id := getId(label)
	n := &global.nav
	n.addElement(id, rect, true)
	if !n.hasFocus || n.focusId != id {
		return 0
	}
	return n.adjust
}

// Holds the nav still for the next frame: its inputs don't move the focus, scroll or press anything. Call it every frame while the gamepad's input goes to something else (ie a key bind that waits for its key)
func NavHold() {
	global.nav.hold = true
}

// Returns true while the nav focus is on a NavAdjust element, which Accept starts editing rather than pressing
func NavFocusAdjusts() bool {
	n := &global.nav
	if !n.active || !n.hasFocus {
		return false
	}
	focus, ok := n.find(n.focusId)
	return ok && focus.adjusts
}

// Returns true while the nav focus is on a scrolled list that shows nothing to focus. Moving up or down scrolls it, and nothing is pressed
func NavFocusScrolls() bool {
	n := &global.nav
	if !n.active || !n.hasFocus {
		return false
	}
	focus, ok := n.find(n.focusId)
	return ok && focus.scrolls
}

// Returns true while a NavAdjust element is being edited. So that its value can be saved once the edit ends, like once a drag ends
func NavEditing() bool {
	return global.nav.editing
}

// Returns true on the frame that Back ended an edit, so that the Back press doesn't also leave the menu
func NavTookBack() bool {
	return global.nav.tookBack
}

func (n *navState) addCandidate(id eid, rect glitch.Rect) {
	n.addElement(id, rect, false)
}

func (n *navState) addElement(id eid, rect glitch.Rect, adjusts bool) {
	n.lastAdded = id
	if !n.enabled || n.skip > 0 || n.group()&n.groups == 0 {
		return
	}
	n.candidates = append(n.candidates, navElement{id: id, rect: rect, layer: global.sorter.Layer(), adjusts: adjusts})
}

// Registers a scrolled list, so that moving the focus toward its end scrolls it before the focus leaves it
// Note: Not skipped like a candidate is (See: navState.skip), because the scrollbar that registers it skips its own parts
func (n *navState) addScrollRegion(id eid, rect glitch.Rect, up, down bool) {
	if !n.enabled {
		return
	}
	n.regions = append(n.regions, navScrollRegion{id, rect, global.sorter.Layer(), up, down, n.group()&n.groups != 0})
}

// Makes each list that can scroll, but shows nothing to focus, a stop of its own (ie text, or a list scrolled past its last button). Otherwise the focus could never get into it again, to scroll it back
// Note: Must run after last frame's elements are swapped in
func (n *navState) addListStops() {
	for _, r := range n.lastRegions {
		if !r.stop || !(r.up || r.down) || n.anyCandidateIn(r.rect) {
			continue
		}
		n.lastCandidates = append(n.lastCandidates, navElement{id: r.id, rect: r.rect, layer: r.layer, scrolls: true})
	}
}

func (n *navState) anyCandidateIn(rect glitch.Rect) bool {
	for _, c := range n.lastCandidates {
		if rect.Contains(c.rect.Center()) {
			return true
		}
	}
	return false
}

func (n *navState) addOccluder(id eid, rect glitch.Rect) {
	if !n.enabled {
		return
	}
	n.occluders = append(n.occluders, navElement{id: id, rect: rect, layer: global.sorter.Layer()})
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
	n.regions, n.lastRegions = n.lastRegions[:0], n.regions
	n.groupStack = n.groupStack[:0] // Note: So that a push without a pop doesn't outlive its frame

	mX, mY := mousePosition()
	mouse := glitch.Vec2{mX, mY}
	win := g.win
	mouseUsed := win.MouseUsed()

	now := time.Now()
	dt := min(now.Sub(n.lastTime), navMaxCursorStep).Seconds()
	n.lastTime = now

	n.lastStart, n.lastStartIn, n.lastHasStart = n.start, n.startIn, n.hasStart
	n.lastRoutes, n.routes = n.routes, navRoutes{}
	n.hasStart = false

	justEnabled := n.enabled && !n.wasEnabled
	n.wasEnabled = n.enabled
	n.adjust, n.tookBack = 0, false
	held := n.hold
	n.hold = false

	// Note: Last frame's elements were collected for the old groups, so the focus can't search them. It snaps once this frame's are collected
	regrouped := n.groups != n.lastGroups
	n.lastGroups = n.groups
	if regrouped {
		n.lastCandidates = n.lastCandidates[:0]
	} else {
		n.addListStops()
	}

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
		if held {
			dir, scrollY, cursor = navNone, 0, glitch.Vec2{}
		}

		if mouseUsed {
			n.active = false
		}
		if regrouped && n.active {
			// Note: Already navigating, but the groups changed (ie a menu opened over the HUD), so the focus starts over from the middle of the screen
			n.hasFocus, n.snap, n.retryDir, n.fromMiddle, n.snapIn = false, true, navNone, true, glitch.Rect{}
			dir = navNone
			g.pointer.pos = Bounds().Center()
		}
		gamepadOpened := (justEnabled || regrouped) && win.LastInputDevice() == glitch.InputGamepad
		// Note: A focus asked for while the gamepad is in use (ie a page changed by a key that isn't a nav input) shows, rather than waiting on the next nav input
		focusAsked := n.hasFocusNear && win.LastInputDevice() == glitch.InputGamepad
		if gamepadOpened || focusAsked || dir != navNone || scrollY != 0 || cursor != (glitch.Vec2{}) || anyJustPressed(in.Accept) || anyJustPressed(in.Secondary) {
			if !n.active {
				// Note: The input that starts navigating only picks up the focus, rather than also moving it
				n.active = true
				n.hasFocus = false
				n.snap = true
				n.snapIn = glitch.Rect{}
				n.waitRelease = true // Note: So that an Accept that starts navigating doesn't press what the mouse was over
				dir = navNone
				g.pointer.pos = mouse
				// Note: A screen's offered start wins over where the mouse was left (See: NavOfferStart)
				n.fromMiddle = gamepadOpened || n.lastHasStart
				if gamepadOpened {
					// Note: The mouse is idle somewhere unrelated, so the snap starts from the middle of the screen, where menus usually are
					g.pointer.pos = Bounds().Center()
				}
			}
		}
		if n.hasFocusNear && n.active {
			n.hasFocus, n.snap, n.retryDir, n.fromMiddle, n.snapIn = false, true, navNone, false, n.focusNearIn
			g.pointer.pos = n.focusNear
		}
	}
	n.hasFocusNear = false

	last := g.pointer
	g.pointer.scroll = glitch.Vec2{}
	g.pointer.scroll.X, g.pointer.scroll.Y = win.MouseScroll()

	g.pointer.pending = false
	if !n.active {
		n.dragLatched, n.waitRelease, n.editing = false, false, false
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

	inert := false // Note: Then Accept and Secondary don't press anything, like while held
	if cursor != (glitch.Vec2{}) {
		// Note: Scaled by the push squared, so that a small push gives fine control
		n.hasFocus, n.snap, n.retryDir, n.editing = false, false, navNone, false
		bounds := Bounds()
		step := cursor.Scaled(cursor.Len() * n.input.CursorSpeed * bounds.H() * dt)
		pos := g.pointer.pos.Add(step)
		g.pointer.pos = glitch.Vec2{clamp(bounds.Min.X, bounds.Max.X, pos.X), clamp(bounds.Min.Y, bounds.Max.Y, pos.Y)}
	} else {
		if !held {
			dir, inert = n.updateEdit(dir)
		}
		// Note: Offered by the menu that just opened, which only draws (and offers) from the frame after it opens. The pointer waits on the snap until then, so it can move without hovering anything
		if n.snap && n.fromMiddle && n.lastHasStart {
			g.pointer.pos, n.snapIn = n.lastStart, n.lastStartIn
		}
		g.pointer.scroll.Y += n.updateFocus(dir, g.pointer.pos)
		if n.hasFocus {
			g.pointer.pos = n.focusRect.Center()
		}
		// Note: So that nothing is hovered at the spot the snap starts from (ie a tooltip at the middle of the screen for a frame)
		g.pointer.pending = !n.hasFocus && n.snap
		if focus, ok := n.find(n.focusId); ok && n.hasFocus && focus.scrolls {
			inert = true
		}
	}
	g.pointer.scroll.Y += scrollY

	g.pointer.down[PointerPrimary] = n.primaryDown(g.dragId != invalidId) && !inert && !held
	g.pointer.down[PointerSecondary] = anyPressed(n.input.Secondary) && !inert && !held
	for b := range g.pointer.down {
		g.pointer.pressed[b] = g.pointer.down[b] && !last.down[b]
		g.pointer.released[b] = !g.pointer.down[b] && last.down[b]
	}
	g.pointer.repeated[PointerPrimary] = g.pointer.down[PointerPrimary] && anyTriggered(n.input.Accept) && !g.pointer.pressed[PointerPrimary]
	g.pointer.repeated[PointerSecondary] = g.pointer.down[PointerSecondary] && anyTriggered(n.input.Secondary) && !g.pointer.pressed[PointerSecondary]
}

// Starts and ends the edit of the focused NavAdjust element, and steps it while it is edited. Returns the direction left to move the focus (none while editing), and whether the focus is on a NavAdjust element
func (n *navState) updateEdit(dir navDir) (navDir, bool) {
	focus, ok := n.find(n.focusId)
	if !ok || !n.hasFocus || !focus.adjusts {
		n.editing = false
		return dir, false
	}

	accept := anyJustPressed(n.input.Accept)
	if !n.editing {
		if accept {
			n.editing = true
			n.waitRelease = true // Note: So that the Accept doesn't press whatever the focus is on when it is let go
		}
		return dir, true
	}

	back := anyJustPressed(n.input.Back)
	if accept || back {
		n.editing, n.tookBack = false, back
		n.waitRelease = true
		return navNone, true
	}
	switch dir {
	case navLeft:
		n.adjust = -1
	case navRight:
		n.adjust = 1
	}
	return navNone, true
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
			// Note: The focus was closed, scrolled away or covered (ie by a popup), so it moves to the nearest element that can be seen. One in its scrolled list if there is one, so that scrolling the focus out of view (ie past a list's last button) doesn't drop it out of the list
			center := n.focusRect.Center()
			list, inList := n.focusRegion()
			n.hasFocus = (inList && n.focusNearest(center, &list.rect)) || n.focusNearest(center, nil)
			n.retryDir = navNone // Note: The focus already landed on what the scroll revealed (ie leaving a list's stop), so the move isn't retried from there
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
			// Note: A snap to an asked for start only lands where it was asked to. A move goes anywhere
			var within *glitch.Rect
			if dir == navNone && n.snapIn != (glitch.Rect{}) {
				within = &n.snapIn
			}
			n.hasFocus = n.focusNearest(pointer, within)
		}
		// Note: The snap stays set until it finds an element, because there are none on the frame that navigating is enabled (they are only collected while it is enabled)
		if n.hasFocus {
			n.snap = false
		}
		return 0
	}

	region, inList := n.focusRegion()
	if n.retryDir != navNone {
		// Note: Only retry if the focused element moved with the scroll. If it stayed put, then the list's elements are positional and the scroll already moved the focus onto the next item
		if dir == navNone && n.focusRect.Center() != n.retryRect.Center() {
			dir = n.retryDir
		}
		n.retryDir = navNone
		if dir == navNone {
			return 0
		}
		// Note: Doesn't scroll again, and stays in the list if the scroll revealed nothing that way
		if best := n.best(dir); best >= 0 && !n.leaves(region, inList, best) {
			n.focusOn(best)
		}
		return 0
	}
	if dir == navNone {
		return 0
	}

	// Note: A list that can still scroll that way keeps the focus: it scrolls, rather than the focus leaving it for an element past its end
	// Note: A route set for the focus replaces the move's search (See: NavRoute)
	if r := n.lastRoutes; r.has[dir-navUp] && r.from == n.focusId {
		n.focusNearest(r.to[dir-navUp], nil)
		return 0
	}

	canScroll := inList && ((dir == navUp && region.up) || (dir == navDown && region.down))
	best := n.best(dir)
	if best >= 0 && !(canScroll && n.leaves(region, inList, best)) {
		n.focusOn(best)
		return 0
	}

	// Note: Scroll the list under the focus (which may reveal more elements)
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

// Focuses the visible candidate nearest to the point, only among those in the rect if one is given. Returns false if there are none
func (n *navState) focusNearest(point glitch.Vec2, within *glitch.Rect) bool {
	best, bestDist := -1, math.Inf(1)
	for i, c := range n.lastCandidates {
		dist := c.rect.Center().DistSq(point)
		if dist < bestDist && !n.occluded(c) && (within == nil || within.Contains(c.rect.Center())) {
			best, bestDist = i, dist
		}
	}
	if best < 0 {
		return false
	}
	n.focusOn(best)
	return true
}

// Returns the innermost scrolled list that the focus is in (or is the stop of). The same one that the pointer's scroll goes to, because the pointer sits on the focus
func (n *navState) focusRegion() (navScrollRegion, bool) {
	for _, r := range n.lastRegions {
		if r.id == n.focusId {
			return r, true
		}
	}
	center := n.focusRect.Center()
	best, bestArea := -1, math.Inf(1)
	for i, r := range n.lastRegions {
		area := r.rect.W() * r.rect.H()
		if area < bestArea && r.rect.Contains(center) {
			best, bestArea = i, area
		}
	}
	if best < 0 {
		return navScrollRegion{}, false
	}
	return n.lastRegions[best], true
}

// Returns true if moving to the candidate would take the focus out of its scrolled list
func (n *navState) leaves(region navScrollRegion, inList bool, candidate int) bool {
	return inList && !region.rect.Contains(n.lastCandidates[candidate].rect.Center())
}

// Moves the focus to the best visible candidate in the direction. Returns false if there isn't one
func (n *navState) move(dir navDir) bool {
	best := n.best(dir)
	if best < 0 {
		return false
	}
	n.focusOn(best)
	return true
}

func (n *navState) focusOn(candidate int) {
	n.focusId = n.lastCandidates[candidate].id
	n.focusRect = n.lastCandidates[candidate].rect
}

// Returns the index of the best visible candidate in the direction, or -1 if there isn't one
// Note: A candidate that shares a row (or column) with the focus always beats one that doesn't, however much closer, so that moving through a grid or along a row stays in it (ie right from a slider goes to its button, rather than to a nearer element in the next row)
func (n *navState) best(dir navDir) int {
	d := dir.vec()
	best, bestScore, bestShared := -1, math.Inf(1), false
	for i, c := range n.lastCandidates {
		if c.id == n.focusId {
			continue
		}
		score, shared, ok := navScore(n.focusRect, c.rect, d)
		if !ok || (bestShared && !shared) || (shared == bestShared && score >= bestScore) {
			continue
		}
		if !n.occluded(c) {
			best, bestScore, bestShared = i, score, shared
		}
	}
	return best
}

// Scores how good of a move it is from one rect to another in the direction. Lower is better. Also returns whether the rect shares a row (or column) with the one moved from. Returns false if the rect isn't in that direction
func navScore(from, to glitch.Rect, dir glitch.Vec2) (score float64, shared bool, ok bool) {
	delta := to.Center().Sub(from.Center())
	along := delta.Dot(dir)
	if along < 1 {
		return 0, false, false
	}
	perp := math.Abs(delta.Dot(glitch.Vec2{-dir.Y, dir.X}))

	if dir.X != 0 {
		shared = from.Min.Y < to.Max.Y && to.Min.Y < from.Max.Y
	} else {
		shared = from.Min.X < to.Max.X && to.Min.X < from.Max.X
	}
	if shared {
		return along + perp*0.25, true, true
	}
	return along + perp*2, false, true
}
