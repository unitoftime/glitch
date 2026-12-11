package glitch

import (
	"math"

	"github.com/unitoftime/glitch/internal/glfw"
	"github.com/unitoftime/glitch/internal/mainthread"
)

// Gamepad buttons are Keys, so they work anywhere a key does (eg Pressed, JustPressed, Repeated and keybinds)
// Every connected gamepad is merged into one, so these read from whichever gamepad is used
// Note: The layout is xbox-like and positional. ie GamepadA is the bottom face button on every gamepad. See GamepadKeyDescription for the label printed on it
// Note: These are numbered from a fixed base (rather than after KeyLast, which differs between desktop and browser), so stored keybinds stay valid
const (
	GamepadA Key = gamepadKeyBase + iota
	GamepadB
	GamepadX
	GamepadY
	GamepadLeftBumper
	GamepadRightBumper
	GamepadBack
	GamepadStart
	GamepadGuide
	GamepadLeftThumb
	GamepadRightThumb
	GamepadDpadUp
	GamepadDpadRight
	GamepadDpadDown
	GamepadDpadLeft

	// Analog inputs, as buttons that are pressed past a threshold. For the analog values see GamepadTrigger and GamepadStick
	GamepadLeftTrigger
	GamepadRightTrigger
	GamepadLeftStickUp
	GamepadLeftStickDown
	GamepadLeftStickLeft
	GamepadLeftStickRight
	GamepadRightStickUp
	GamepadRightStickDown
	GamepadRightStickLeft
	GamepadRightStickRight

	GamepadFirst = GamepadA
	GamepadLast  = GamepadRightStickRight

	// The last input that can be a Key (keyboard keys, mouse buttons and gamepad buttons)
	InputLast = GamepadLast
)

// PlayStation names for the face buttons
const (
	GamepadCross    = GamepadA
	GamepadCircle   = GamepadB
	GamepadSquare   = GamepadX
	GamepadTriangle = GamepadY
)

const gamepadKeyBase Key = 512

// Note: Fails to compile if the keyboard keys ever reach the gamepad keys
const _ = uint(gamepadKeyBase - KeyLast - 1)

const gamepadKeyCount = int(GamepadLast-GamepadFirst) + 1

// Returns true if the key is one of the gamepad's (a button, a trigger or a stick direction)
func IsGamepadKey(k Key) bool {
	return k >= GamepadFirst && k <= GamepadLast
}

type GamepadStick uint8

const (
	StickLeft GamepadStick = iota
	StickRight
)

type GamepadTrigger uint8

const (
	TriggerLeft GamepadTrigger = iota
	TriggerRight
)

// The family of a gamepad, so that the right button labels and glyphs can be shown
type GamepadKind uint8

const (
	GamepadKindGeneric GamepadKind = iota
	GamepadKindXbox
	GamepadKindPlayStation
	GamepadKindNintendo
	GamepadKindSteam // Valve devices, including the Steam Deck and the Steam Input virtual gamepad
)

func gamepadKindFromVendor(vendor uint16) GamepadKind {
	switch vendor {
	case 0x045e:
		return GamepadKindXbox
	case 0x054c:
		return GamepadKindPlayStation
	case 0x057e:
		return GamepadKindNintendo
	case 0x28de:
		return GamepadKindSteam
	}
	return GamepadKindGeneric
}

// The kind of device that the player used last
type InputDevice uint8

const (
	InputKeyboardMouse InputDevice = iota
	InputGamepad
)

const (
	defaultGamepadDeadzone = 0.2

	// Analog inputs press past the press threshold and release under the release threshold, so they don't flicker at the edge
	analogPressThreshold   = 0.5
	analogReleaseThreshold = 0.35

	// How far (in pixels) the mouse must travel since the gamepad was last used to count as using the mouse. Added up over frames, so that a slow move counts, while a bumped desk doesn't switch the LastInputDevice
	mouseTravelThreshold = 8.0

	// How far (in radians) past the diagonal a stick must turn before its held direction key lets go (See: updateStickDirections)
	stickDirectionHysteresis = 10 * math.Pi / 180
)

// A held stick direction stays pressed while the push's sideways part is at most this many times its part along the direction
var stickDirectionKeepSlope = math.Tan(math.Pi/4 + stickDirectionHysteresis)

// The directions of a stick's keys, in the order of the keys: Up, Down, Left, Right
var stickDirections = [4]Vec2{{0, 1}, {0, -1}, {-1, 0}, {1, 0}}

// The merged state of every connected gamepad
type gamepadInput struct {
	polled    []glfw.GamepadState // This frame's gamepads. Reused between frames
	connected bool
	kind      GamepadKind
	deadzone  float64
	sticks    [2]Vec2    // After the deadzone, with +Y up
	triggers  [2]float64 // From 0 to 1
	down      [gamepadKeyCount]bool
	lastDown  [gamepadKeyCount]bool
}

// Merges the polled gamepads into one. Returns true if the gamepad was used this frame (a button was pressed or a stick left its resting position)
func (g *gamepadInput) update() bool {
	g.lastDown = g.down
	lastSticks := g.sticks

	g.connected = len(g.polled) > 0
	g.down = [gamepadKeyCount]bool{}
	g.triggers = [2]float64{}
	var sticks [2]Vec2

	for i := range g.polled {
		pad := &g.polled[i]
		active := false
		for b, pressed := range pad.Buttons {
			g.down[b] = g.down[b] || pressed
			active = active || pressed
		}
		for s := range sticks {
			// Note: The stick with the largest push wins, so that a resting gamepad doesn't cancel out a used one
			v := Vec2{float64(pad.Axes[2*s]), -float64(pad.Axes[2*s+1])}
			if v.LenSq() > sticks[s].LenSq() {
				sticks[s] = v
			}
			active = active || v.Len() > g.deadzone
		}
		for t := range g.triggers {
			v := float64(pad.Axes[4+t])
			g.triggers[t] = max(g.triggers[t], v)
			active = active || v > analogPressThreshold
		}

		if active || (i == 0 && g.kind == GamepadKindGeneric) {
			g.kind = gamepadKindFromVendor(pad.Vendor)
		}
	}

	for s := range sticks {
		g.sticks[s] = applyDeadzone(sticks[s], g.deadzone)
	}

	analogs := [...]struct {
		key   Key
		value float64
	}{
		{GamepadLeftTrigger, g.triggers[TriggerLeft]},
		{GamepadRightTrigger, g.triggers[TriggerRight]},
	}
	for _, a := range analogs {
		i := a.key - GamepadFirst
		if g.lastDown[i] {
			g.down[i] = a.value > analogReleaseThreshold
		} else {
			g.down[i] = a.value > analogPressThreshold
		}
	}
	g.updateStickDirections(StickLeft, GamepadLeftStickUp)
	g.updateStickDirections(StickRight, GamepadRightStickUp)

	used := false
	for i := range g.down {
		used = used || (g.down[i] && !g.lastDown[i])
	}
	for s := range g.sticks {
		used = used || (g.sticks[s] != Vec2{} && lastSticks[s] == Vec2{})
	}
	return used
}

// Sets the stick's direction keys (first is its Up key), which are four way exclusive, so that a diagonal push presses one direction rather than two
// The direction nearest the push is pressed, and it stays pressed until the push turns stickDirectionHysteresis past the diagonal, so that a push near the diagonal doesn't flicker between them
// Note: The push along the direction must also pass the analog thresholds, like a trigger's
func (g *gamepadInput) updateStickDirections(stick GamepadStick, first Key) {
	v := g.sticks[stick]
	base := int(first - GamepadFirst)

	pick := -1
	for d, u := range stickDirections {
		if !g.lastDown[base+d] {
			continue
		}
		along := v.Dot(u)
		sideways := math.Abs(v.Dot(Vec2{-u.Y, u.X}))
		if along > analogReleaseThreshold && sideways <= along*stickDirectionKeepSlope {
			pick = d
		}
	}
	if pick < 0 {
		best := analogPressThreshold
		for d, u := range stickDirections {
			if along := v.Dot(u); along > best {
				pick, best = d, along
			}
		}
	}

	for d := range stickDirections {
		g.down[base+d] = d == pick
	}
}

// Merges this frame's gamepads, sets the gamepad buttons that were just pressed and released, and tracks the LastInputDevice
// Note: Runs after the input swap, so that the gamepad's just pressed and released land in this frame's input
func (w *Window) updateGamepad() {
	gamepadUsed := w.gamepad.update()
	for i := range w.gamepad.down {
		key := GamepadFirst + Key(i)
		w.input.justPressed[key] = w.gamepad.down[i] && !w.gamepad.lastDown[i]
		w.input.justReleased[key] = !w.gamepad.down[i] && w.gamepad.lastDown[i]
	}

	moved := w.mousePosition.Dist(w.lastMousePosition)
	w.lastMousePosition = w.mousePosition
	w.mouseTravel += moved
	clicked := w.input.justPressed[MouseButtonLeft] || w.input.justPressed[MouseButtonRight] || w.input.justPressed[MouseButtonMiddle]
	w.mouseUsed = clicked || (moved > 0 && w.mouseTravel > mouseTravelThreshold)

	if w.input.keyboardMouseUsed || w.mouseUsed {
		w.lastInputDevice = InputKeyboardMouse
	}
	if gamepadUsed {
		w.lastInputDevice = InputGamepad
		w.mouseTravel = 0
	}
}

// Returns true if the mouse was used this frame: one of its buttons was pressed, or it moved, having traveled far enough since the gamepad was last used (See: LastInputDevice)
func (w *Window) MouseUsed() bool {
	return w.mouseUsed
}

// Zeroes a stick inside the deadzone, and rescales the rest so that it still ramps smoothly from 0 to 1
func applyDeadzone(v Vec2, deadzone float64) Vec2 {
	l := v.Len()
	if l <= deadzone {
		return Vec2{}
	}
	scaled := min(1, (l-deadzone)/(1-deadzone))
	return v.Scaled(scaled / l)
}

// Returns true if any gamepad is connected
// Note: In the browser, a gamepad only shows up after one of its buttons is pressed
func (w *Window) GamepadConnected() bool {
	return w.gamepad.connected
}

// Returns the kind of the gamepad that was used last
func (w *Window) GamepadKind() GamepadKind {
	return w.gamepad.kind
}

// Returns the stick position, with the deadzone applied. Each axis ranges from -1 to +1, with +Y pointing up
func (w *Window) GamepadStick(stick GamepadStick) Vec2 {
	return w.gamepad.sticks[stick]
}

// Returns how far the trigger is pulled, from 0 to 1
func (w *Window) GamepadTrigger(trigger GamepadTrigger) float64 {
	return w.gamepad.triggers[trigger]
}

// Sets the radius (from 0 to 1) that a stick must leave before it registers. Defaults to 0.2
func (w *Window) SetGamepadDeadzone(deadzone float64) {
	w.gamepad.deadzone = min(max(deadzone, 0), 0.95)
}

// Returns the kind of device that the player used last. Useful for picking which button glyphs and cursor to show
func (w *Window) LastInputDevice() InputDevice {
	return w.lastInputDevice
}

// Adds gamepad mappings in the SDL_GameControllerDB format (gamecontrollerdb.txt), so that more devices are recognized as gamepads. Returns false if the mappings couldn't be parsed
// Note: The browser maps gamepads itself, so there this does nothing and returns false
func (w *Window) UpdateGamepadMappings(mappings string) bool {
	var ok bool
	mainthread.Call(func() {
		ok = glfw.UpdateGamepadMappings(mappings)
	})
	return ok
}

// Returns the label printed on the gamepad button for this kind of gamepad (eg "Cross" for GamepadA on a PlayStation gamepad)
// Returns "" if the key isn't a gamepad button
// Note: Nintendo labels its face buttons in mirrored positions, so GamepadA (the bottom button) is labeled "B" there
func GamepadKeyDescription(k Key, kind GamepadKind) string {
	if !IsGamepadKey(k) {
		return ""
	}
	i := k - GamepadFirst
	switch kind {
	case GamepadKindXbox, GamepadKindSteam:
		return gamepadNamesXbox[i]
	case GamepadKindPlayStation:
		return gamepadNamesPlayStation[i]
	case GamepadKindNintendo:
		return gamepadNamesNintendo[i]
	}
	return gamepadNamesGeneric[i]
}

var gamepadNamesGeneric = [gamepadKeyCount]string{
	"A", "B", "X", "Y", "LB", "RB", "Back", "Start", "Guide", "LS", "RS",
	"D-Pad Up", "D-Pad Right", "D-Pad Down", "D-Pad Left",
	"LT", "RT",
	"L-Stick Up", "L-Stick Down", "L-Stick Left", "L-Stick Right",
	"R-Stick Up", "R-Stick Down", "R-Stick Left", "R-Stick Right",
}

var gamepadNamesXbox = [gamepadKeyCount]string{
	"A", "B", "X", "Y", "LB", "RB", "View", "Menu", "Guide", "LS", "RS",
	"D-Pad Up", "D-Pad Right", "D-Pad Down", "D-Pad Left",
	"LT", "RT",
	"L-Stick Up", "L-Stick Down", "L-Stick Left", "L-Stick Right",
	"R-Stick Up", "R-Stick Down", "R-Stick Left", "R-Stick Right",
}

var gamepadNamesPlayStation = [gamepadKeyCount]string{
	"Cross", "Circle", "Square", "Triangle", "L1", "R1", "Share", "Options", "PS", "L3", "R3",
	"D-Pad Up", "D-Pad Right", "D-Pad Down", "D-Pad Left",
	"L2", "R2",
	"L-Stick Up", "L-Stick Down", "L-Stick Left", "L-Stick Right",
	"R-Stick Up", "R-Stick Down", "R-Stick Left", "R-Stick Right",
}

var gamepadNamesNintendo = [gamepadKeyCount]string{
	"B", "A", "Y", "X", "L", "R", "-", "+", "Home", "LS", "RS",
	"D-Pad Up", "D-Pad Right", "D-Pad Down", "D-Pad Left",
	"ZL", "ZR",
	"L-Stick Up", "L-Stick Down", "L-Stick Left", "L-Stick Right",
	"R-Stick Up", "R-Stick Down", "R-Stick Left", "R-Stick Right",
}
