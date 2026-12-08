package main

import (
	"fmt"
	_ "image/png"

	"github.com/unitoftime/flow/glm"
	"github.com/unitoftime/glitch"
	"github.com/unitoftime/glitch/examples/assets"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	glitch.Run(run)
}

func run() {
	win, err := glitch.NewWindow(1920, 1080, "Glitch Demo", glitch.WindowConfig{
		Vsync: true,
	})
	check(err)

	img, err := assets.LoadImage("gopher.png")
	check(err)

	texture := glitch.NewTexture(img, false)
	sprite := glitch.NewSprite(texture, texture.Bounds())

	// atlasImg, err := assets.LoadImage("atlas-msdf.png")
	// check(err)
	// atlasJson := glitch.SdfAtlas{}
	// err = assets.LoadJson("atlas-msdf.json", &atlasJson)
	// check(err)
	// atlas, err := glitch.AtlasFromSdf(atlasJson, atlasImg, 1.0)
	// check(err)

	// text := atlas.Text("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", 1.0)
	// text.Material().SetUniform("u_threshold", 0.6) // TODO: Should mostly come from default

	// A screenspace camera
	camera := glitch.NewCameraOrtho()

	for !win.Closed() {
		if win.Pressed(glitch.KeyEscape) {
			win.Close()
		}

		for k := glitch.GamepadFirst; k <= glitch.GamepadLast; k++ {
			if win.JustPressed(k) {
				fmt.Println("Just Pressed:", glitch.GamepadKeyDescription(k, win.GamepadKind()))
			}
			if win.JustReleased(k) {
				fmt.Println("Just Released:", glitch.GamepadKeyDescription(k, win.GamepadKind()))
			}
		}

		camera.SetOrtho2D(win.Bounds())
		camera.SetView2D(0, 0, 1, 1)
		glitch.SetCamera(camera)

		glitch.Clear(win, glm.Greyscale(0.5))

		// mat := glitch.Mat4Ident
		// text.Draw(win, *mat.Translate(100, 100, 0))

		center := win.Bounds().Center()

		// Sticks
		{
			mat := glitch.Mat4Ident
			mat.Translate(center.X-200, center.Y, 0)
			stick := win.GamepadStick(glitch.StickLeft).Scaled(100)
			mat.Translate(stick.X, stick.Y, 0)
			sprite.Draw(win, mat)
		}
		{
			mat := glitch.Mat4Ident
			mat.Translate(center.X+200, center.Y, 0)
			stick := win.GamepadStick(glitch.StickRight).Scaled(100)
			mat.Translate(stick.X, stick.Y, 0)
			sprite.Draw(win, mat)
		}

		// Triggers
		{
			mat := glitch.Mat4Ident
			mat.Translate(center.X-400, center.Y+win.GamepadTrigger(glitch.TriggerLeft)*100, 0)
			sprite.Draw(win, mat)
		}
		{
			mat := glitch.Mat4Ident
			mat.Translate(center.X+400, center.Y+win.GamepadTrigger(glitch.TriggerRight)*100, 0)
			sprite.Draw(win, mat)
		}

		win.Update()
	}
}
