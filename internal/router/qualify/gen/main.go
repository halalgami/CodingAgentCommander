// Command gen renders the qualification image: one word, large, black on
// white. Run `go run ./internal/router/qualify/gen` and commit qualify.png.
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"

	"github.com/halalgami/CodingAgentCommander/internal/router/qualify"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func main() {
	face := basicfont.Face7x13
	small := image.NewRGBA(image.Rect(0, 0, 7*len(qualify.Word)+8, 21))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	d := font.Drawer{Dst: small, Src: image.Black, Face: face, Dot: fixed.P(4, 15)}
	d.DrawString(qualify.Word)
	const scale = 7 // 13 px glyphs become 91 px
	big := image.NewRGBA(image.Rect(0, 0, small.Bounds().Dx()*scale, small.Bounds().Dy()*scale))
	for y := 0; y < big.Bounds().Dy(); y++ {
		for x := 0; x < big.Bounds().Dx(); x++ {
			big.Set(x, y, color.RGBAModel.Convert(small.At(x/scale, y/scale)))
		}
	}
	f, err := os.Create("internal/router/qualify/qualify.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, big); err != nil {
		log.Fatal(err)
	}
}
