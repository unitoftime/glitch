//go:build !js

package glfw

import (
	"strconv"
	"strings"

	"github.com/go-gl/glfw/v3.3/glfw"
)

// The joysticks that are connected and have a gamepad mapping, indexed by joystick id
// Note: Kept current by the joystick callback, so that only connected gamepads are read each frame
var gamepads struct {
	connected [MaxGamepads]bool
	vendor    [MaxGamepads]uint16
}

func initGamepads() {
	glfw.SetJoystickCallback(func(joy glfw.Joystick, event glfw.PeripheralEvent) {
		refreshGamepad(joy)
	})
	refreshAllGamepads()
}

func refreshAllGamepads() {
	for i := range MaxGamepads {
		refreshGamepad(glfw.Joystick(i))
	}
}

func refreshGamepad(joy glfw.Joystick) {
	i := int(joy)
	if i < 0 || i >= MaxGamepads {
		return
	}
	// Note: A joystick without a gamepad mapping isn't a gamepad. It may become one if mappings are added (See: UpdateGamepadMappings)
	gamepads.connected[i] = joy.IsGamepad()
	gamepads.vendor[i] = 0
	if gamepads.connected[i] {
		gamepads.vendor[i] = guidVendor(joy.GetGUID())
	}
}

// Returns the USB vendor id from an SDL style joystick guid, or 0 if it can't be read
// Note: The vendor is the little endian uint16 at bytes 4-5. XInput devices on windows instead have a guid that starts with "xinput" in hex, and they are all xbox-like
func guidVendor(guid string) uint16 {
	if strings.HasPrefix(guid, "78696e707574") {
		return 0x045e // Microsoft
	}
	if len(guid) < 12 {
		return 0
	}
	v, err := strconv.ParseUint(guid[8:12], 16, 16)
	if err != nil {
		return 0
	}
	return uint16(v>>8) | uint16(v<<8)
}

// Appends the state of every connected gamepad to dst
// Note: Must be called from the main thread
func PollGamepads(dst []GamepadState) []GamepadState {
	for i := range gamepads.connected {
		if !gamepads.connected[i] {
			continue
		}
		// Note: This allocates a small state each call, which is fine for the handful of gamepads that are ever connected
		state := glfw.Joystick(i).GetGamepadState()
		if state == nil {
			continue
		}

		var pad GamepadState
		for b := range pad.Buttons {
			pad.Buttons[b] = state.Buttons[b] == glfw.Press
		}
		pad.Axes = state.Axes
		// Note: glfw reports triggers from -1 (released) to +1, so they are renormalized to [0, 1]
		pad.Axes[4] = (pad.Axes[4] + 1) / 2
		pad.Axes[5] = (pad.Axes[5] + 1) / 2
		pad.Vendor = gamepads.vendor[i]

		dst = append(dst, pad)
	}
	return dst
}

// Adds gamepad mappings in the SDL_GameControllerDB format. Returns false if the mappings couldn't be parsed
// Note: Must be called from the main thread
func UpdateGamepadMappings(mappings string) bool {
	ok := glfw.UpdateGamepadMappings(mappings)
	refreshAllGamepads() // Note: Joysticks that just got a mapping are now gamepads
	return ok
}
