//go:build js && wasm

package glfw

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"syscall/js"
)

// The number of float32 values each gamepad takes in the shared buffer: buttons, then axes, then the vendor id
const gamepadStride = GamepadButtonCount + GamepadAxisCount + 1

// Note: Reading gamepads through syscall/js one value at a time is slow enough to show up in the frame time. So a small javascript function packs every gamepad into one buffer, which is copied into go with a single call
var gamepads struct {
	poll      js.Value // Packs the gamepads into buf and returns how many it packed. Bound to its arguments, so it is invoked without any
	bytes     js.Value // A byte view of the buffer that poll packs into
	data      [MaxGamepads * gamepadStride * 4]byte
	connected int // Counted from the gamepadconnected and gamepaddisconnected events. Polling is skipped while this is 0
}

// Packs each standard mapped gamepad into buf (a Float32Array), and returns the number packed
// Note: The standard mapping is reordered into the glfw button order. The triggers are buttons 6 and 7 in the standard mapping, and are packed as axes
// Note: getGamepads throws if a permissions policy blocks it (eg an iframe without allow="gamepad"), so that reads as no gamepads
// Note: The vendor is parsed from the id. Chrome ids contain "Vendor: 054c", Firefox ids start with "54c-ce6-". It is cached per index, because the id rarely changes
const gamepadPollSource = `
const order = [0, 1, 2, 3, 4, 5, 8, 9, 16, 10, 11, 12, 15, 13, 14];
const ids = [], vendors = [];
function vendor(id) {
	const m = /Vendor: ([0-9a-f]{4})/i.exec(id) || /^([0-9a-f]{1,4})-[0-9a-f]{1,4}-/i.exec(id);
	if (m) return parseInt(m[1], 16);
	if (/xinput/i.test(id)) return 0x045e;
	return 0;
}
return function(buf, max) {
	let pads;
	try { pads = navigator.getGamepads(); } catch (e) { return 0; }
	let n = 0;
	for (let i = 0; i < pads.length && n < max; i++) {
		const gp = pads[i];
		if (!gp || !gp.connected || gp.mapping !== "standard") continue;
		const b = gp.buttons, a = gp.axes, o = n * ` + "%STRIDE%" + `;
		for (let j = 0; j < order.length; j++) {
			const s = order[j];
			buf[o + j] = (s < b.length && b[s].pressed) ? 1 : 0;
		}
		for (let j = 0; j < 4; j++) buf[o + 15 + j] = j < a.length ? a[j] : 0;
		buf[o + 19] = b.length > 6 ? b[6].value : 0;
		buf[o + 20] = b.length > 7 ? b[7].value : 0;
		if (ids[i] !== gp.id) { ids[i] = gp.id; vendors[i] = vendor(gp.id); }
		buf[o + 21] = vendors[i];
		n++;
	}
	return n;
};`

// Returns the number of gamepads that are already connected
const gamepadCountSource = `
try {
	let n = 0;
	for (const gp of navigator.getGamepads()) if (gp && gp.connected) n++;
	return n;
} catch (e) { return 0; }`

func initGamepads() {
	// Note: The gamepad API is only available in secure contexts (https or localhost)
	if isNilOrUndefined(navigator) || isNilOrUndefined(navigator.Get("getGamepads")) {
		return
	}

	source := strings.ReplaceAll(gamepadPollSource, "%STRIDE%", strconv.Itoa(gamepadStride))
	poll := js.Global().Get("Function").New(source).Invoke()
	buf := js.Global().Get("Float32Array").New(MaxGamepads * gamepadStride)
	gamepads.poll = poll.Call("bind", js.Null(), buf, MaxGamepads)
	gamepads.bytes = js.Global().Get("Uint8Array").New(buf.Get("buffer"))

	// Note: A gamepad that connected before this ran (ie a button pressed while the game was loading) already fired its event, so it is counted here
	gamepads.connected = js.Global().Get("Function").New(gamepadCountSource).Invoke().Int()

	// Note: Browsers only expose a gamepad after one of its buttons is pressed while the page has focus, and that is when gamepadconnected fires
	htmlWindow.Call("addEventListener", "gamepadconnected", js.FuncOf(func(this js.Value, args []js.Value) any {
		gamepads.connected++
		return nil
	}))
	htmlWindow.Call("addEventListener", "gamepaddisconnected", js.FuncOf(func(this js.Value, args []js.Value) any {
		gamepads.connected = max(0, gamepads.connected-1)
		return nil
	}))
}

// Appends the state of every connected gamepad to dst
// Note: Gamepads that don't use the standard mapping are skipped, because their buttons can't be identified
func PollGamepads(dst []GamepadState) []GamepadState {
	if gamepads.connected <= 0 || gamepads.poll.IsUndefined() {
		return dst
	}

	n := gamepads.poll.Invoke().Int()
	if n <= 0 {
		return dst
	}
	data := gamepads.data[:n*gamepadStride*4]
	js.CopyBytesToGo(data, gamepads.bytes)

	for p := range n {
		vals := data[p*gamepadStride*4:]
		read := func(i int) float32 {
			return math.Float32frombits(binary.LittleEndian.Uint32(vals[i*4:]))
		}

		var pad GamepadState
		for b := range pad.Buttons {
			pad.Buttons[b] = read(b) != 0
		}
		for a := range pad.Axes {
			pad.Axes[a] = read(GamepadButtonCount + a)
		}
		pad.Vendor = uint16(read(GamepadButtonCount + GamepadAxisCount))
		dst = append(dst, pad)
	}
	return dst
}

// Note: The browser maps gamepads itself, so this does nothing and returns false
func UpdateGamepadMappings(mappings string) bool {
	return false
}
