package glitch

import (
	"fmt"
	"image"
	"time"

	"github.com/unitoftime/flow/glm"
	"github.com/unitoftime/glitch/internal/gl"
	"github.com/unitoftime/glitch/internal/glfw"
	"github.com/unitoftime/glitch/internal/mainthread"
)

type WindowConfig struct {
	Fullscreen  bool // Indicates the window should be in fullscreen
	Undecorated bool // Indicates the window should be undecorated
	FillMonitor bool // Indicates the window should fill the primary monitor. This will override provided width and height
	Maximized   bool // Indicates the window should be maximized
	Vsync       bool // Indicates the window should use vsync
	// Resizable bool
	Samples int
	Icons   []image.Image
}

type Window struct {
	window *glfw.Window

	config WindowConfig

	closed bool

	width, height int
	resized       bool // Set by the framebuffer size callback, so the next Update can apply the new viewport

	tmpInput, input struct {
		justPressed  [InputLast + 1]bool
		justReleased [InputLast + 1]bool
		repeated     [InputLast + 1]bool
		keyMods      [KeyLast + 1]Mods // The modifiers that came with each key's last press or repeat, see KeyMods

		keyboardMouseUsed bool // Set when a key, mouse button or scroll wheel is pressed. Used to track the LastInputDevice

		scroll struct {
			X, Y float64
		}
	}

	mousePosition     Vec2
	lastMousePosition Vec2    // The mouse position of the last frame. Used to track the LastInputDevice
	mouseTravel       float64 // How far the mouse has moved since the gamepad was last used
	mouseUsed         bool    // See: MouseUsed

	gamepad         gamepadInput
	lastInputDevice InputDevice

	// The back and front buffers for tracking typed characters
	typedBack, typedFront []rune
	// The back and front buffers for text pasted through the browser's paste event, see Pasted
	pastedBack, pastedFront string

	mainthreadUpdate  func()
	mainthreadPressed func()
	pressedKeyCheck   Key
	pressedKeyReturn  bool

	scrollCallbacks      []glfw.ScrollCallback
	keyCallbacks         []glfw.KeyCallback
	mouseButtonCallbacks []glfw.MouseButtonCallback
	charCallbacks        []glfw.CharCallback

	repeatTracker []repeatData
	repeatDelay   time.Duration // amount of time delay to wait after a mouse or gamepad hold to consider it repeated
	repeatPeriod  time.Duration // amount of time in between consecutive repeats after a repeat has started

	lastUpdateTime time.Time

	// Where to restore the window to when it goes back to windowed
	lastWinPos  glm.IVec2
	lastWinSize glm.IVec2
	fillsScreen bool // Set while in windowed fullscreen, see SetWindowedFullscreen
}

type repeatData struct {
	key Key
	dur time.Duration
}

func NewWindow(width, height int, title string, inputConfig WindowConfig) (*Window, error) {
	win := &Window{
		config: inputConfig,

		scrollCallbacks:      make([]glfw.ScrollCallback, 0),
		keyCallbacks:         make([]glfw.KeyCallback, 0),
		mouseButtonCallbacks: make([]glfw.MouseButtonCallback, 0),

		repeatTracker: []repeatData{
			{key: MouseButtonLeft},
			{key: MouseButtonRight},
			{key: MouseButtonMiddle},
			// TODO: Make this configurable
			// TODO: Add all mousebuttons
		},
		repeatDelay:  350 * time.Millisecond, // Note: The total delay for first repeat is delay + period
		repeatPeriod: 150 * time.Millisecond,

		gamepad: gamepadInput{
			deadzone: defaultGamepadDeadzone,
		},

		lastUpdateTime: time.Now(),

		lastWinPos:  glm.IVec2{},
		lastWinSize: glm.IVec2{width, height},
	}

	// Note: Gamepad buttons repeat like mouse buttons do, so that holding a direction can scroll through a menu
	for k := GamepadFirst; k <= GamepadLast; k++ {
		win.repeatTracker = append(win.repeatTracker, repeatData{key: k})
	}

	err := mainthread.CallErr(func() error {
		err := glfw.Init(gl.ContextWatcher)
		if err != nil {
			return err
		}

		glfw.WindowHint(glfw.ContextVersionMajor, 3)
		glfw.WindowHint(glfw.ContextVersionMinor, 3)
		// glfw.WindowHint(glfw.Resizable, config.Resizable)
		if win.config.Samples > 0 {
			glfw.WindowHint(glfw.Samples, win.config.Samples)
		}
		glfw.WindowHint(glfw.OpenGLProfile, glfw.OpenGLCoreProfile)
		glfw.WindowHint(glfw.OpenGLForwardCompatible, glfw.True) // Compatibility - For Mac only?

		// Disables the ability to minimze a fullscreen window
		// glfw.WindowHint(glfw.AutoIconify, glfw.False)

		var fullscreenMonitor *glfw.Monitor
		if win.config.Fullscreen {
			fullscreenMonitor = glfw.GetPrimaryMonitor()
			if fullscreenMonitor == nil {
				win.config.Fullscreen = false // Note: No monitor is available to go fullscreen on, so start windowed
			}

			// Note: These settings are for a fullscreen mode with faster alt tabs (alt tabs dont require mode switch).
			// glfw.WindowHint(glfw.RedBits, mode.RedBits)
			// glfw.WindowHint(glfw.GreenBits, mode.GreenBits)
			// glfw.WindowHint(glfw.BlueBits, mode.BlueBits)
			// glfw.WindowHint(glfw.RefreshRate, mode.RefreshRate)

			// Set a restore point since we are starting fullscreened
			{
				r := glm.R(0, 0, float64(width), float64(height)).CenterScaled(0.8)
				win.lastWinPos = glm.IVec2{int(r.Min.X), int(r.Min.Y)}
				win.lastWinSize = glm.IVec2{int(r.W()), int(r.H())}
			}
		} else if win.config.FillMonitor {
			// Note: If no monitor is available, then we just use the requested width and height
			if mode := glfw.GetPrimaryMonitor().GetVideoMode(); mode != nil {
				width = mode.Width
				height = mode.Height

				// Maximized must be set false because we are going to Fill the monitor manually
				win.config.Maximized = false
				win.fillsScreen = true

				// Set a restore point since we are starting borderless windowed
				{
					r := glm.R(0, 0, float64(width), float64(height)).CenterScaled(0.8)
					win.lastWinPos = glm.IVec2{int(r.Min.X), int(r.Min.Y)}
					win.lastWinSize = glm.IVec2{int(r.W()), int(r.H())}
				}
			}
		}

		if win.config.Undecorated {
			glfw.WindowHint(glfw.Decorated, glfw.False)
		}
		if win.config.Maximized {
			glfw.WindowHint(glfw.Maximized, glfw.True)
		}

		win.window, err = glfw.CreateWindow(width, height, title, fullscreenMonitor, nil)
		if err != nil {
			return err
		}

		win.window.MakeContextCurrent()

		// log.Printf("OpenGL: %s %s %s; %v samples.\n", gl.GetString(gl.VENDOR), gl.GetString(gl.RENDERER), gl.GetString(gl.VERSION), gl.GetInteger(gl.SAMPLES))
		// log.Printf("GLSL: %s.\n", gl.GetString(gl.SHADING_LANGUAGE_VERSION))

		if len(win.config.Icons) > 0 {
			win.window.SetIcon(win.config.Icons)
		}

		if win.config.Samples > 0 {
			// TODO - But how to work with wasm (which enables multisample in the context?)
			gl.Enable(gl.MULTISAMPLE)
		}

		// gl.Enable(gl.DEPTH_TEST)
		// gl.Enable(gl.CULL_FACE)
		// gl.CullFace(gl.BACK)
		// gl.FrontFace(gl.CCW) // Default

		// gl.Enable(gl.BLEND) // TODO: Will this ever need to be disabled?
		// // gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA); // Non premult
		// gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA) // Premult

		if win.config.Vsync {
			glfw.SwapInterval(1)
		} else {
			glfw.SwapInterval(0)
		}

		win.width = width
		win.height = height

		// Note: The viewport is applied by the stateTracker when the window is bound, so here we only record the new size
		win.window.SetFramebufferSizeCallback(func(w *glfw.Window, width, height int) {
			// fmt.Println("Framebuffer size callback", width, height)
			win.width = width
			win.height = height
			win.resized = true
		})

		win.AddScrollCallback(func(w *glfw.Window, xoff float64, yoff float64) {
			// win.window.SetScrollCallback(func(w *glfw.Window, xoff float64, yoff float64) {
			win.tmpInput.scroll.X += xoff
			win.tmpInput.scroll.Y += yoff
			win.tmpInput.keyboardMouseUsed = true
		})

		win.AddMouseButtonCallback(func(w *glfw.Window, button glfw.MouseButton, action glfw.Action, mods glfw.ModifierKey) {
			// win.window.SetMouseButtonCallback(func(w *glfw.Window, button glfw.MouseButton, action glfw.Action, mods glfw.ModifierKey) {
			switch action {
			case glfw.Press:
				win.tmpInput.justPressed[Key(button)] = true
				win.tmpInput.keyboardMouseUsed = true
			case glfw.Release:
				win.tmpInput.justReleased[Key(button)] = true

				// Warning: Repeat events aren't returned for mouse callbacks. so we track them with repeatTracker
				// case glfw.Repeat:
				// 	win.tmpInput.justReleased[Key(button)] = true
			}
		})

		win.AddKeyCallback(func(w *glfw.Window, key glfw.Key, scancode int, action glfw.Action, mods glfw.ModifierKey) {
			// win.window.SetKeyCallback(func(w *glfw.Window, key glfw.Key, scancode int, action glfw.Action, mods glfw.ModifierKey) {
			if key == glfw.KeyUnknown {
				return
			}

			switch action {
			case glfw.Press:
				win.tmpInput.justPressed[Key(key)] = true
				win.tmpInput.keyMods[Key(key)] = Mods(mods) & modsAll
				win.tmpInput.keyboardMouseUsed = true
			case glfw.Release:
				win.tmpInput.justReleased[Key(key)] = true
			case glfw.Repeat:
				win.tmpInput.repeated[Key(key)] = true
				win.tmpInput.keyMods[Key(key)] = Mods(mods) & modsAll
			}
		})

		win.AddCharCallback(func(w *glfw.Window, char rune) {
			// win.window.SetCharCallback(func(w *glfw.Window, char rune) {
			win.typedBack = append(win.typedBack, char)
		})

		win.window.SetPasteCallback(func(w *glfw.Window, text string) {
			win.pastedBack += text
		})

		win.window.SetScrollCallback(func(w *glfw.Window, xoff float64, yoff float64) {
			for _, c := range win.scrollCallbacks {
				c(w, xoff, yoff)
			}
		})
		win.window.SetMouseButtonCallback(func(w *glfw.Window, button glfw.MouseButton, action glfw.Action, mods glfw.ModifierKey) {
			for _, c := range win.mouseButtonCallbacks {
				c(w, button, action, mods)
			}
		})
		win.window.SetKeyCallback(func(w *glfw.Window, key glfw.Key, scancode int, action glfw.Action, mods glfw.ModifierKey) {
			for _, c := range win.keyCallbacks {
				c(w, key, scancode, action, mods)
			}
		})
		win.window.SetCharCallback(func(w *glfw.Window, char rune) {
			for _, c := range win.charCallbacks {
				c(w, char)
			}
		})

		// win.window.SetIconifyCallback(func(w *glfw.Window, iconified bool) {
		// 	if iconified {
		// 		// Window was iconified (ie minimized)
		// 	} else {
		// 		// Window was restored
		// 		gl.Viewport(0, 0, win.width, win.height)
		// 	}
		// })

		// TODO - other callbacks?

		// TODO - A hack for wasm - where the framebuffer doesn't trigger until the view gets resized once, we just set the size based on what the browser window says
		{
			w, h := win.window.GetFramebufferSize()
			win.width = w
			win.height = h
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to create window: %w", err)
	}

	// Now that the GL context is current on the main thread, calls from other goroutines can be detected and queued (See: mainthread.Drain)
	mainthread.SetMainThreadCheck(glfw.OnContextThread)

	win.mainthreadUpdate = func() {
		// TODO - I think this is only useful for webgl because of how my RAF works I think in Firefox it sometimes swaps buffer before finishing the opengl stuff. Weird!
		// TODO - using gl.Finish is bad? https://www.khronos.org/opengl/wiki/Swap_Interval
		// gl.Flush()
		// gl.Finish()
		win.window.SwapBuffers()
		glfw.PollEvents()

		win.mainthreadCacheMousePosition()

		// Note: Gamepads are ignored while the window is unfocused, so that a gamepad used for something else doesn't drive the game
		win.gamepad.polled = win.gamepad.polled[:0]
		if win.window.Focused() {
			win.gamepad.polled = glfw.PollGamepads(win.gamepad.polled)
		}
	}

	win.mainthreadPressed = func() {
		win.pressed()
	}

	win.Update()

	// win.DumpInfo()

	return win, nil
}

func (w *Window) DumpInfo() {
	mainthread.Call(func() {
		fmt.Println("GL Version:", gl.GetString(gl.VERSION))
		fmt.Println("GLSL Version:", gl.GetString(gl.SHADING_LANGUAGE_VERSION))
	})
}

// func checkOpenGLError() {
// 	errorEnum := gl.GetError()
// 	if errorEnum != 0 {
// 		fmt.Println("GL ERROR: ", errorEnum)
// 		panic("GL ERROR")
// 	}
// }

func (w *Window) Update() {
	// Track frame times
	nextLastUpdate := time.Now()
	dt := nextLastUpdate.Sub(w.lastUpdateTime)
	w.lastUpdateTime = nextLastUpdate

	global.finish()

	// Run any GL work that other goroutines queued for the main thread (eg resource creation and finalizer deletes)
	mainthread.Drain()

	mainthread.Call(w.mainthreadUpdate)

	if w.resized {
		w.resized = false
		state.invalidateTarget() // The next draw rebinds its target, which applies the new window viewport
	}

	w.input = w.tmpInput
	w.tmpInput.scroll.X = 0
	w.tmpInput.scroll.Y = 0

	w.tmpInput.justPressed = [InputLast + 1]bool{}
	w.tmpInput.justReleased = [InputLast + 1]bool{}
	w.tmpInput.repeated = [InputLast + 1]bool{}
	w.tmpInput.keyboardMouseUsed = false

	w.updateGamepad()

	for i := range w.repeatTracker {
		key := w.repeatTracker[i].key

		if w.Pressed(key) {
			w.repeatTracker[i].dur += dt

			if over := w.repeatTracker[i].dur - w.repeatDelay; over > 0 {
				// Note: Drops the repeats that a long frame missed, rather than firing them on the frames after it
				w.repeatTracker[i].dur = w.repeatDelay - w.repeatPeriod + (over % w.repeatPeriod)
				w.tmpInput.repeated[key] = true
			}
		} else {
			w.repeatTracker[i].dur = 0
		}
	}

	// --- Swap the typed buffers ---
	{
		backBuf := w.typedBack
		w.typedBack = w.typedFront[:0]
		w.typedFront = backBuf

		w.pastedFront = w.pastedBack
		w.pastedBack = ""
	}
}

func (w *Window) Closed() bool {
	shouldClose := false
	mainthread.Call(func() {
		shouldClose = w.window.ShouldClose()
	})
	if shouldClose {
		w.closed = true
	}
	return w.closed
}

func (w *Window) SetClose(close bool) {
	w.closed = close
	mainthread.Call(func() {
		w.window.SetShouldClose(close)
	})
}

func (w *Window) Close() {
	w.SetClose(true)
}

func (w *Window) Bounds() Rect {
	return glm.R(0, 0, float64(w.width), float64(w.height))
}

func (w *Window) MousePosition() (float64, float64) {
	// w.mainthreadCacheMousePosition() // This would decrease cursor lag a *little* bit
	return w.mousePosition.X, w.mousePosition.Y
}

// You disabled this because its broken between browser and desktop
// func (w *Window) ContentScale() (float64, float64) {
// 	x, y := w.window.GetContentScale()
// 	return float64(x), float64(y)
// }

func (w *Window) mainthreadCacheMousePosition() {
	var x, y float64
	var sx, sy float32
	x, y = w.window.GetCursorPos()

	// TODO - Use callback to get contentScale. There is a function available in glfw library. In javascript though, I'm not sure if there's a way to detect content scale (other than maybe in the framebuffer size callback) But if a window is dragged to another monitor which has a different content scale, then the framebuffer size callback may not trigger, but the content scale will be updated.
	sx, sy = w.window.GetContentScale()
	// We scale the mouse position (which is in window pixel coords) into framebuffer pixel coords by multiplying it by the content scale.

	xPos := x * float64(sx)
	yPos := float64(w.height) - (y * float64(sy)) // This flips the coordinate to quadrant 1
	// return xPos, yPos
	w.mousePosition.X = xPos
	w.mousePosition.Y = yPos

	// fmt.Println("ContentScale:", sx, sy)
	// fmt.Println("CursorPos:", x, y)
	// fmt.Println("FinalMousePos:", w.mousePosition)
}

// // Returns true if the key was pressed in the last frame
func (w *Window) JustPressed(key Key) bool {
	if key == KeyUnknown {
		return false
	}
	return w.input.justPressed[key]
}

func (w *Window) JustReleased(key Key) bool {
	if key == KeyUnknown {
		return false
	}
	return w.input.justReleased[key]
}

// Returns the modifiers that were held when the key was last pressed or repeated, so check JustPressed or Repeated first. Only for keyboard keys
// Note: These come with the key's own event, so they're right even when Pressed isn't. A modifier's release can go missing (ie when a window manager's shortcut grabs the keyboard), which leaves Pressed reporting it held until the window next loses focus
func (w *Window) KeyMods(key Key) Mods {
	if key < 0 || key > KeyLast {
		return 0
	}
	return w.input.keyMods[key]
}

func (w *Window) Repeated(key Key) bool {
	if key == KeyUnknown {
		return false
	}
	return w.input.repeated[key]
}

// Binds the window as the OpenGL render targe
func (w *Window) Bind() {
	state.bindFramebuffer(w, gl.NoFramebuffer, w.Bounds())
}

// Reads a rectangle of the window's frame as a collection of bytes
// func (w *Window) ReadFrame(rect Rect, dst []byte) {
// 	mainthreadCall(func() {
// 		gl.BindFramebuffer(gl.FRAMEBUFFER, gl.NoFramebuffer)
// 		// TODO Note: https://docs.gl/es3/glReadPixels#:~:text=glReadPixels%20returns%20pixel%20data%20from,parameters%20are%20set%20with%20glPixelStorei.
// 		// Format and Type Enums define the expected pixel format and type to return to the byte buffer. Right now I have that hardcoded to gl.RGBA and gl.UNSIGNED_BYTE, respectively
// 		gl.ReadPixels(dst, int(rect.Min[0]), int(rect.Min[1]), int(rect.W()), int(rect.H()), gl.RGBA, gl.UNSIGNED_BYTE)
// 	})
// }

func (w *Window) Pressed(key Key) bool {
	if key == KeyUnknown {
		return false
	}
	if IsGamepadKey(key) {
		return w.gamepad.down[key-GamepadFirst]
	}
	// TODO: You could cache these every frame to avoid calling mainthread call (ie {unset, pressed, unpressed})

	w.pressedKeyCheck = key
	mainthread.Call(w.mainthreadPressed)
	return w.pressedKeyReturn
}

func (w *Window) pressed() {
	key := w.pressedKeyCheck

	var action glfw.Action
	if isMouseKey(key) {
		action = w.window.GetMouseButton(glfw.MouseButton(key))
	} else {
		action = w.window.GetKey(glfw.Key(key))
	}

	w.pressedKeyReturn = false
	if action == glfw.Press || action == glfw.Repeat {
		w.pressedKeyReturn = true
	}
}

// func (w *Window) Pressed(key Key) bool {
// 	var action glfw.Action
// 	mainthreadCall(func() {
// 		if isMouseKey(key) {
// 			action = w.window.GetMouseButton(glfw.MouseButton(key))
// 		} else {
// 			action = w.window.GetKey(glfw.Key(key))
// 		}
// 	})

// 	if action == glfw.Press || action == glfw.Repeat {
// 		return true
// 	}
// 	return false
// }

// Don't cache the returned buffer because it gets overwritten
func (w *Window) Typed() []rune {
	// TODO - should I copy just to be safe?
	return w.typedFront
}

// Returns the text that was pasted this frame through the browser's paste event, or "" if none was
// Note: The browser only hands over the clipboard in its paste event, so Clipboard is empty there. On desktop this is always empty, and the paste shortcut reads Clipboard instead
func (w *Window) Pasted() string {
	return w.pastedFront
}

func (w *Window) MouseScroll() (float64, float64) {
	return w.input.scroll.X, w.input.scroll.Y
}

type CursorMode uint8

const (
	CursorNormal   CursorMode = iota // A normal cursor
	CursorHidden                     // A normal cursor, but not rendered
	CursorDisabled                   // Hides and locks the cursor
)

func (w *Window) SetCursor(mode CursorMode) {
	mainthread.Call(func() {
		if mode == CursorNormal {
			w.window.SetInputMode(glfw.CursorMode, glfw.CursorNormal)
		} else if mode == CursorHidden {
			w.window.SetInputMode(glfw.CursorMode, glfw.CursorHidden)
		} else if mode == CursorDisabled {
			w.window.SetInputMode(glfw.CursorMode, glfw.CursorDisabled)
		}
	})
}

// Used to check if we are in browser and we are hidden. If not in a web browser this will always return false. Should be used to selectively disable code that shouldn't be run when the browser is hidden
func (w *Window) BrowserHidden() bool {
	return w.window.BrowserHidden()
}

// TODO - rename. Also potentially allow for multiple swaps?
func (w *Window) SetVSync(enable bool) {
	mainthread.Call(func() {
		w.config.Vsync = enable
		w.setSwap()
	})
}

// Returns true if vsync is enabled
func (w *Window) VSync() bool {
	return w.config.Vsync
}

func (w *Window) Fullscreen() bool {
	return w.config.Fullscreen
}
func (w *Window) SetFullscreen() {
	w.setFullscreen(true)
}

// Sets windowed mode, but sets the window to fill the entire screen
// This is basically to setting a borderless windowed fullscreen mode
// This is similar to Maximize, except is more appropriate for ensuring the screen is filled
func (w *Window) SetWindowedFullscreen() {
	mainthread.Call(func() {
		w.saveLastWindow()
		if !w.window.SetWindowToFillScreen() {
			return // Skip: No monitor is available, so the window is unchanged
		}

		// Note: In windows, when going to fullscreen, it looks like vsync data gets lost during SetMonitor, So I will manually reset swapinterval here
		// GLFW Issue: https://github.com/glfw/glfw/issues/1072
		w.setSwap()

		// Update the config value
		w.config.Fullscreen = false
		w.fillsScreen = true
	})
}

// Restores the window to the last windowed state. Effectively removing exclusive fullscreen or windowed fullscreen
func (w *Window) RestoreWindowed() {
	if w.config.Fullscreen {
		w.setFullscreen(false)
	} else {
		mainthread.Call(func() {
			w.restoreLastWindow()
		})
	}
}

func (w *Window) Decorated() bool {
	return !w.config.Undecorated
}
func (w *Window) SetDecorations(value bool) {
	w.config.Undecorated = !value
	mainthread.Call(func() {
		w.window.SetDecorations(value)
	})
}

// func (w *Window) Maximize() {
// 	w.config.Maximized = true
// 	mainthread.Call(func() {
// 		w.window.Maximize()
// 	})
// }
// func (w *Window) Restore() {
// 	w.config.Maximized = false
// 	mainthread.Call(func() {
// 		w.window.Restore()
// 	})
// }

func (w *Window) setFullscreen(value bool) {
	mainthread.Call(func() {
		if value && !w.config.Fullscreen {
			// If going fullscreen, and not currently fullscreen
			w.saveLastWindow()

			if !w.window.SetFullscreen() {
				return // Skip: No monitor is available, so stay windowed
			}
		} else if !value && w.config.Fullscreen {
			// If going windowed and not currently windowed
			w.restoreLastWindow()
		}

		// Note: In windows, when going to fullscreen, it looks like vsync data gets lost during SetMonitor, So I will manually reset swapinterval here
		// GLFW Issue: https://github.com/glfw/glfw/issues/1072
		w.setSwap()

		// Update the config value
		w.config.Fullscreen = value
	})
}

func (w *Window) setSwap() {
	if w.config.Vsync {
		glfw.SwapInterval(1)
	} else {
		glfw.SwapInterval(0)
	}
}

// Saves where the window is, so that it can be restored
// Note: Does nothing if the window already covers the screen, because that isn't a place to restore it to
func (w *Window) saveLastWindow() {
	if w.config.Fullscreen || w.fillsScreen {
		return
	}

	x, y := w.window.GetPos()
	w.lastWinPos = glm.IVec2{x, y}
	width, height := w.window.GetSize()
	w.lastWinSize = glm.IVec2{width, height}
}

func (w *Window) restoreLastWindow() {
	w.fillsScreen = false
	w.window.SetWindowed(w.lastWinPos.X, w.lastWinPos.Y, w.lastWinSize.X, w.lastWinSize.Y)
}

// Returns true if the window is embedded in an iframe, else returns false.
// Always returns false on desktop
func (w *Window) EmbeddedIframe() bool {
	return w.window.EmbeddedIframe()
}

func (w *Window) Add(filler GeometryFiller, mat glMat4, mask RGBA, material Material) {
	setTarget(w)
	global.Add(filler, mat, mask, material)
}

// Sets the icon of the window
// Note: Currently in browser, this does nothing
func (w *Window) SetIcon(images []image.Image) {
	mainthread.Call(func() {
		w.window.SetIcon(images)
	})
}

// By default, when running in browser. If the page unloads (ctrl-w or exit) an alert box will appear "Are you sure you want to leave?"
// If you pass a true to this function the alert box will not be shown
func (w *Window) SetSkipWarningOnBrowserClose(value bool) {
	w.window.SetSkipWarningOnBrowserClose(value)
}

// Returns the text on the system clipboard
// Note: In the browser this is always empty, because it only gives the clipboard to its paste event. See Pasted
func (w *Window) Clipboard() string {
	var str string
	mainthread.Call(func() {
		str = w.window.GetClipboardString()
	})
	return str
}

// Sets the text on the system clipboard
// Note: In the browser this goes through its clipboard API, which needs the page to be served over https (or localhost) and focused
func (w *Window) SetClipboard(str string) {
	mainthread.Call(func() {
		w.window.SetClipboardString(str)
	})
}

// --- Dear Imgui required ---
func (w *Window) GetMouse() (x, y float64) {
	return w.window.GetCursorPos()
}

func (w *Window) GetMouseButton(b glfw.MouseButton) glfw.Action {
	return w.window.GetMouseButton(b)
}

func (w *Window) DisplaySize() [2]float32 {
	// width, height := w.Window.GetSize()
	return [2]float32{float32(w.width), float32(w.height)}
}
func (w *Window) FramebufferSize() [2]float32 {
	return w.DisplaySize()
}

func (w *Window) AddScrollCallback(cb glfw.ScrollCallback) {
	w.scrollCallbacks = append(w.scrollCallbacks, cb)
	// fmt.Println("Adding new scroll callback. Currently: ", len(w.scrollCallbacks))
}

func (w *Window) AddKeyCallback(cb glfw.KeyCallback) {
	w.keyCallbacks = append(w.keyCallbacks, cb)
	// fmt.Println("Adding new key callback. Currently: ", len(w.keyCallbacks))
}

func (w *Window) AddCharCallback(cb glfw.CharCallback) {
	w.charCallbacks = append(w.charCallbacks, cb)
	// fmt.Println("Adding new char callback. Currently: ", len(w.charCallbacks))
}

func (w *Window) AddMouseButtonCallback(cb glfw.MouseButtonCallback) {
	w.mouseButtonCallbacks = append(w.mouseButtonCallbacks, cb)
	// fmt.Println("Adding new mouse button callback. Currently: ", len(w.mouseButtonCallbacks))
}
