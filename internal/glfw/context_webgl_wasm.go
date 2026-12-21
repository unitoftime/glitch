//go:build js && wasm
// +build js,wasm

package glfw

import (
	"errors"
	"syscall/js"
)

// Note: WebGL2 only, because every shader is written for it (#version 300 es)
func newContext(canvas js.Value, ca *contextAttributes) (js.Value, error) {
	attrs := map[string]interface{}{
		"alpha":                           ca.Alpha,
		"depth":                           ca.Depth,
		"stencil":                         ca.Stencil,
		"antialias":                       ca.Antialias,
		"premultipliedAlpha":              ca.PremultipliedAlpha,
		"preserveDrawingBuffer":           ca.PreserveDrawingBuffer,
		"preferLowPowerToHighPerformance": ca.PreferLowPowerToHighPerformance,
		"failIfMajorPerformanceCaveat":    ca.FailIfMajorPerformanceCaveat,
	}

	gl := canvas.Call("getContext", "webgl2", attrs)
	if !gl.IsNull() {
		return gl, nil
	}

	if js.Global().Get("WebGL2RenderingContext").IsUndefined() {
		return js.Value{}, errors.New("the browser doesn't support webgl2")
	}
	// Note: Usually hardware acceleration is off, or the browser blocks the graphics driver
	return js.Value{}, errors.New("the browser supports webgl2, but couldn't create a context")
}

type contextAttributes struct {
	Alpha                           bool
	Depth                           bool
	Stencil                         bool
	Antialias                       bool
	PremultipliedAlpha              bool
	PreserveDrawingBuffer           bool
	PreferLowPowerToHighPerformance bool
	FailIfMajorPerformanceCaveat    bool
}

// https://www.glfw.org/docs/3.3/window_guide.html
func defaultAttributes() *contextAttributes {
	return &contextAttributes{
		Alpha:                 false,
		Depth:                 true,
		Stencil:               false,
		Antialias:             false,
		PremultipliedAlpha:    false,
		PreserveDrawingBuffer: false,
	}
}
