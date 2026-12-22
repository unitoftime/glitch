package glitch

import "github.com/unitoftime/flow/glm"

// Sorting
// 1. FBO Target
// 2. Shader program
// 3. Geometry

// TODO - This whole file needs to be rewritten. I'm thinking:
// 1. Single renderpass wrapper that lets met toggle all configs, shaders, meshes, etc
// 2. Things that are changed infrequently: SetBlah()
// 3. Things that change frequently: include in draw command

type ProgrammaticGeom interface {
	// TODO: I think instead of BufferPool maybe just pass the shader (which has access to the buffer pool)
	// TODO: I think you can simplify all of the draw options into one struct and pass it by pointer
	Fill(*BufferPool, glMat4, RGBA) *VertexBuffer
	Bounds() glm.Box
}

type fillType uint8

const (
	fillTypeNone fillType = iota
	fillTypeMesh
	fillTypeProgrammatic
	fillTypeQuad
	fillTypeText
	// fillTypeSprite
)

// A tagged union of the geometry types that can be drawn. fillType selects which fields are used
// Note: Quads and text are stored inline rather than through the ProgrammaticGeom interface, because putting them in an interface heap allocates them on every draw
// Note: The variants share the ref field to keep this struct small, because it gets copied several times per draw. Storing a pointer in an interface doesn't allocate
type GeometryFiller struct {
	fillType fillType
	ref      any      // Mesh: *Mesh, Programmatic: ProgrammaticGeom, Quad: *Texture, Text: *Atlas
	str      string   // Text: The string to draw
	scale    float64  // Text: The scale to draw at
	quad     quadGeom // Quad: The frame and origin of the quad
	// sprite spriteDraw
}

// Returns the mesh, or nil if this isn't a mesh
func (g GeometryFiller) meshRef() *Mesh {
	mesh, _ := g.ref.(*Mesh)
	return mesh
}

func (g GeometryFiller) textDraw() textDraw {
	return textDraw{
		atlas: g.ref.(*Atlas),
		text:  g.str,
		scale: g.scale,
	}
}

// returns true if the filler is blank for some reason
func (g GeometryFiller) empty() bool {
	return g.fillType == fillTypeNone
}

// Returns a prebuild VertexBuffer, or nil if does not exist
func (g GeometryFiller) GetBuffer() *VertexBuffer {
	mesh := g.meshRef()
	if mesh == nil {
		return nil
	}

	return mesh.GetBuffer()
}

// TODO: I think instead of BufferPool maybe just pass the shader (which has access to the buffer pool)
// TODO: I think you can simplify all of the draw options into one struct and pass it by pointer
func (g GeometryFiller) Fill(pool *BufferPool, mat glMat4, col RGBA) *VertexBuffer {
	switch g.fillType {
	case fillTypeMesh:
		return g.ref.(*Mesh).Fill(pool, mat, col)
	case fillTypeProgrammatic:
		return g.ref.(ProgrammaticGeom).Fill(pool, mat, col)
	case fillTypeQuad:
		return g.quad.Fill(pool, mat, col, g.ref.(*Texture))
	case fillTypeText:
		return g.textDraw().Fill(pool, mat, col)
		// case fillTypeSprite:
		// 	return g.sprite.Fill(pool, mat, col)
	}

	return nil
}

func (g GeometryFiller) Bounds() glm.Box {
	switch g.fillType {
	case fillTypeMesh:
		return g.ref.(*Mesh).Bounds()
	case fillTypeProgrammatic:
		return g.ref.(ProgrammaticGeom).Bounds()
	case fillTypeQuad:
		return g.quad.Bounds()
	case fillTypeText:
		return g.textDraw().Bounds()
		// case fillTypeSprite:
		// 	return g.sprite.Bounds()
	}
	return glm.Box{}
}

type BatchTarget interface {
	Add(GeometryFiller, glMat4, RGBA, Material)
	// Add(*Mesh, glMat4, RGBA, Material, bool)
	// SetShader(*Shader)
}

type Target interface {
	// TODO - Should this be differentiated from being a source Vs a target binding. For example, I'm using this now to bind the target that we draw to. But If I want to have another function on frambuffers to use them as image texture inputs, what would that API be called?
	Bind()
}
