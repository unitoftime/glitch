// Package glfw experimentally provides a glfw-like API
// with desktop (via glfw) and browser (via HTML5 canvas) backends.
//
// It is used for creating a GL context and receiving events.
//
// Note: This package is currently in development. The API is incomplete and may change.
package glfw

// ContextWatcher is a general mechanism for being notified when context is made current or detached.
type ContextWatcher interface {
	// OnMakeCurrent is called after a context is made current.
	// context is is a platform-specific representation of the context, or nil if unavailable.
	OnMakeCurrent(context interface{})

	// OnDetach is called after the current context is detached.
	OnDetach()
}

// VidMode describes a single video mode.
type VidMode struct {
	Width       int // The width, in pixels, of the video mode.
	Height      int // The height, in pixels, of the video mode.
	RedBits     int // The bit depth of the red channel of the video mode.
	GreenBits   int // The bit depth of the green channel of the video mode.
	BlueBits    int // The bit depth of the blue channel of the video mode.
	RefreshRate int // The refresh rate, in Hz, of the video mode.
}

// The most gamepads that are read at once
const MaxGamepads = 16

const (
	GamepadButtonCount = 15
	GamepadAxisCount   = 6
)

// The state of one connected gamepad, remapped to the standard (xbox-like) layout
// Buttons are ordered: A, B, X, Y, LeftBumper, RightBumper, Back, Start, Guide, LeftThumb, RightThumb, DpadUp, DpadRight, DpadDown, DpadLeft
// Axes are ordered: LeftX, LeftY, RightX, RightY, LeftTrigger, RightTrigger
// Note: Sticks range from -1 to +1 with +Y pointing down. Triggers range from 0 to 1
type GamepadState struct {
	Buttons [GamepadButtonCount]bool
	Axes    [GamepadAxisCount]float32
	Vendor  uint16 // The USB vendor id of the device, or 0 if it is unknown
}
