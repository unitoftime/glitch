package glitch

import (
	"runtime"

	"github.com/unitoftime/flow/glm"
	"github.com/unitoftime/glitch/internal/gl"
	"github.com/unitoftime/glitch/internal/mainthread"
)

type Frame struct {
	fbo      gl.Framebuffer
	tex      *Texture
	depth    gl.Texture
	mesh     *Mesh
	material Material
	bounds   Rect
}

// Type? Color, depth, stencil?
func NewFrame(bounds Rect, smooth bool) *Frame {
	var frame = &Frame{}

	// Create texture
	frame.tex = NewEmptyTexture(int(bounds.W()), int(bounds.H()), smooth)

	frame.setBounds(bounds)
	frame.material = NewMaterial(GetDefaultSpriteShader())
	frame.material.texture = frame.tex

	mainthread.Call(func() {
		frame.fbo = gl.CreateFramebuffer()
		gl.BindFramebuffer(gl.FRAMEBUFFER, frame.fbo)
		gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, frame.tex.texture, 0)

		// https://webgl2fundamentals.org/webgl/lessons/webgl-render-to-texture.html
		// TODO - maybe centralize this into texture creation api
		// TODO - make fbo depth attachment optional
		frame.depth = gl.CreateTexture()
		gl.BindTexture(gl.TEXTURE_2D, frame.depth)
		frame.mainthreadAllocateDepth()
		gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.TEXTURE_2D, frame.depth, 0)

		// Restore the tracked bindings, so creating a frame never changes the current render state
		state.mainthreadApplyFramebuffer()
		state.mainthreadApplyTexture()
	})

	runtime.SetFinalizer(frame, (*Frame).delete)
	return frame
}

// Resizes the frame in place, reusing its GPU objects. Prefer this over making a new frame (ie when the window resizes), because a replaced frame holds its GPU memory until it is garbage collected
// Note: The contents are undefined afterwards, so clear the frame before drawing to it. The material and the texture pointer stay the same
func (f *Frame) Resize(bounds Rect) {
	if f.bounds == bounds {
		return
	}

	global.flush() // Pending geometry may draw to this frame or sample from it, so draw it while the frame still has its old contents

	f.setBounds(bounds)
	f.tex.width, f.tex.height = int(bounds.W()), int(bounds.H())
	mainthread.Call(func() {
		gl.BindTexture(gl.TEXTURE_2D, f.tex.texture)
		f.tex.mainthreadAllocate(nil)

		gl.BindTexture(gl.TEXTURE_2D, f.depth)
		f.mainthreadAllocateDepth()

		state.mainthreadApplyTexture() // Restore the tracked texture binding
	})

	state.invalidateTarget() // If the frame is bound, then the next draw rebinds it, which applies the new viewport
}

func (f *Frame) setBounds(bounds Rect) {
	f.bounds = bounds
	f.mesh = NewQuadMesh(bounds, glm.R(0, 1, 1, 0)) // In case we want to draw the fbo to another target
}

// Allocates the depth texture's GPU storage at the size of the color texture, replacing any that it had
// Note: The depth texture must be bound
func (f *Frame) mainthreadAllocateDepth() {
	// gl.TexImage2DFull(gl.TEXTURE_2D, 0, gl.DEPTH24_STENCIL8, f.tex.width, f.tex.height, gl.DEPTH_STENCIL, gl.UNSIGNED_INT_24_8, nil)
	gl.TexImage2DFull(gl.TEXTURE_2D, 0, gl.DEPTH_COMPONENT24, f.tex.width, f.tex.height, gl.DEPTH_COMPONENT, gl.UNSIGNED_INT, nil)
}

func (f *Frame) Bounds() Rect {
	return f.bounds
}

func (f *Frame) Texture() *Texture {
	return f.tex
}

func (f *Frame) Draw(target BatchTarget, matrix Mat4) {
	f.DrawColorMask(target, matrix, RGBA{1.0, 1.0, 1.0, 1.0})
}
func (f *Frame) DrawColorMask(target BatchTarget, matrix Mat4, mask RGBA) {
	// pass.SetTexture(0, s.texture)
	target.Add(f.mesh.g(), glm4(matrix), mask, f.material)
}

func (f *Frame) RectDraw(target BatchTarget, bounds Rect) {
	f.RectDrawColorMask(target, bounds, White)
}

func (f *Frame) RectDrawColorMask(target BatchTarget, bounds Rect, mask RGBA) {
	matrix := Mat4Ident
	matrix.Scale(bounds.W()/f.bounds.W(), bounds.H()/f.bounds.H(), 1).
		Translate(bounds.Min.X, bounds.Min.Y, 0)
	// Note: because frames are anchored to the bottom left, we don't have to shift by center
	// .Translate(bounds.W()/2 + bounds.Min[0], bounds.H()/2 + bounds.Min[1], 0)
	f.DrawColorMask(target, matrix, mask)
}

func (f *Frame) delete() {
	mainthread.CallNonBlock(func() {
		gl.DeleteFramebuffer(f.fbo)
		gl.DeleteTexture(f.depth)
	})
}

func (f *Frame) Bind() {
	state.bindFramebuffer(f, f.fbo, f.bounds)
}

func (f *Frame) Material() *Material {
	return &f.material
}

func (f *Frame) Add(filler GeometryFiller, mat glMat4, mask RGBA, material Material) {
	setTarget(f)
	global.Add(filler, mat, mask, material)
}
