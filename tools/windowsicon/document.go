package main

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/tc-hib/winres"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
	"vivapad/internal/fileassociation"
)

func renderDocumentIcon(kind fileassociation.DocumentIcon) (*winres.Icon, error) {
	doc, err := renderDocument(kind)
	if err != nil {
		return nil, err
	}
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}
	frames := make([]image.Image, 0, len(sizes))
	for _, size := range sizes {
		frame := image.NewRGBA(image.Rect(0, 0, size, size))
		xdraw.CatmullRom.Scale(frame, frame.Bounds(), doc, doc.Bounds(), draw.Src, nil)
		if size <= 24 {
			drawSmallLabel(frame, kind)
		}
		frames = append(frames, frame)
	}
	return winres.NewIconFromImages(frames)
}

func renderDocument(kind fileassociation.DocumentIcon) (image.Image, error) {
	bounds := image.Rect(0, 0, 256, 256)
	doc := image.NewRGBA(bounds)
	paper := vector.NewRasterizer(256, 256)
	paper.MoveTo(41, 15)
	paper.LineTo(161, 15)
	paper.LineTo(215, 69)
	paper.LineTo(215, 241)
	paper.LineTo(41, 241)
	paper.ClosePath()
	paper.Draw(doc, bounds, image.NewUniform(color.RGBA{226, 233, 242, 255}), image.Point{})

	paper.Reset(256, 256)
	paper.MoveTo(161, 15)
	paper.LineTo(215, 69)
	paper.LineTo(161, 69)
	paper.ClosePath()
	paper.Draw(doc, bounds, image.NewUniform(color.RGBA{164, 177, 197, 255}), image.Point{})

	accent := documentAccent(kind.Color)
	draw.Draw(doc, image.Rect(63, 84, 120, 96), accent, image.Point{}, draw.Src)
	draw.Draw(doc, image.Rect(20, 112, 236, 205), accent, image.Point{}, draw.Src)

	faceSource, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(faceSource, &opentype.FaceOptions{Size: 54, DPI: 72})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	label := font.Drawer{Dst: doc, Src: image.White, Face: face}
	label.Dot = fixed.Point26_6{X: fixed.I(128) - label.MeasureString(kind.Label)/2, Y: fixed.I(177)}
	label.DrawString(kind.Label)
	return doc, nil
}

func documentAccent(rgb uint32) *image.Uniform {
	return image.NewUniform(color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255})
}

// Each octal digit represents one row in a 3-by-5 pixel glyph.
var smallGlyphs = map[rune]uint16{
	'A': 0o25755, 'B': 0o65656, 'C': 0o74447, 'D': 0o65556, 'E': 0o74647,
	'F': 0o74644, 'G': 0o74557, 'H': 0o55755, 'I': 0o72227, 'J': 0o31116,
	'K': 0o55655, 'L': 0o44447, 'M': 0o57755, 'N': 0o57775, 'O': 0o25552,
	'P': 0o65644, 'Q': 0o75571, 'R': 0o65655, 'S': 0o74317, 'T': 0o72222,
	'U': 0o55557, 'V': 0o55552, 'W': 0o55775, 'X': 0o55255, 'Y': 0o55222,
	'Z': 0o71247, '+': 0o02720, '#': 0o57575,
}

func drawSmallLabel(frame *image.RGBA, kind fileassociation.DocumentIcon) {
	size := frame.Bounds().Dx()
	top, bottom := size*7/16, size*14/16
	draw.Draw(frame, image.Rect(0, top, size, bottom), documentAccent(kind.Color), image.Point{}, draw.Src)
	x := (size - (len(kind.Label)*4 - 1)) / 2
	y := (top + bottom - 5) / 2
	for _, letter := range kind.Label {
		glyph := smallGlyphs[letter]
		for row := 0; row < 5; row++ {
			for col := 0; col < 3; col++ {
				if glyph&(1<<(14-3*row-col)) != 0 {
					frame.SetRGBA(x+col, y+row, color.RGBA{255, 255, 255, 255})
				}
			}
		}
		x += 4
	}
}
