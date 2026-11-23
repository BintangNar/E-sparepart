package qrlabel

import (
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	stddraw "image/draw"
	"image/png"
	"math"

	"github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/label_template.png
var templateFS embed.FS

//go:embed assets/bigTemplate.png
var templateBigFS embed.FS

//go:embed assets/fonts/RobotoCondensed-Bold.ttf
var fontFS embed.FS

// ---- Small label layout constants (1003x295px, 9x3cm) ----
const (
	canvasWidth  = 1003
	canvasHeight = 295

	qrBoxX    = 70
	qrBoxY    = 35
	qrBoxSize = 216

	kodeOracleColStart = 0
	kodeOracleColEnd   = 357
	kodeOracleTextY    = 268

	// lokasi — the big, prominent field (top row, no label text)
	lokasiX         = 430
	lokasiBaselineY = 144
	lokasiMaxWidth  = 530
	lokasiStartPt   = 110.0

	// deskripsi — the small field (bottom row, "Nama Part" label stays in template)
	deskripsiX         = 434
	deskripsiBaselineY = 240
	deskripsiMaxWidth  = 526
	deskripsiStartPt   = 28.0

	minFontPt = 10.0
	fontDPI   = 80
)

// ---- Big label layout constants (1181x709px, 10x6cm) ----
const (
	bigCanvasWidth  = 1181
	bigCanvasHeight = 709

	bigValueX        = 436
	bigValueMaxWidth = 494
	bigStartPt       = 32.0

	namaItemBaselineY     = 213
	deskripsiBigBaselineY = 319
	kodeOracleBaselineY   = 425
	jenisMesinBaselineY   = 537
	lokasiBigBaselineY    = 648
)

var (
	boldFont *opentype.Font
	black    = image.NewUniform(color.Black)
)

func init() {
	fontBytes, err := fontFS.ReadFile("assets/fonts/RobotoCondensed-Bold.ttf")
	if err != nil {
		panic(fmt.Sprintf("qrlabel: failed to read embedded font: %v", err))
	}
	f, err := opentype.Parse(fontBytes)
	if err != nil {
		panic(fmt.Sprintf("qrlabel: failed to parse embedded font: %v", err))
	}
	boldFont = f
}

const (
	FormatSmall = "small"
	FormatLarge = "large"
)

type Part struct {
	KodeOracle string
	NamaItem   string
	Deskripsi  string
	JenisMesin string
	Lokasi     string
}

func Generate(format string, p Part) ([]byte, error) {
	switch format {
	case FormatSmall:
		return GenerateLabel(p.KodeOracle, p.Deskripsi, p.Lokasi)

	case FormatLarge:
		return GenerateDetailLabel(p.KodeOracle, p.NamaItem, p.Deskripsi, p.JenisMesin, p.Lokasi)
	}
	return nil, fmt.Errorf("qrlabel: unknown format %q", format)
}

// ==================== SMALL LABEL (9x3cm) ====================

// GenerateLabel composes the small label: template background + QR code +
// kode_oracle text + lokasi (big) + deskripsi (small), returned as PNG bytes
// with physical size metadata embedded (9x3cm).
func GenerateLabel(kodeOracle, deskripsi, lokasi string) ([]byte, error) {
	canvas, err := loadTemplateCanvas()
	if err != nil {
		return nil, err
	}

	if err := drawQRCode(canvas, kodeOracle); err != nil {
		return nil, err
	}

	drawCenteredSmallText(canvas, kodeOracle, kodeOracleColStart, kodeOracleColEnd, kodeOracleTextY)

	// lokasi is the big, top-row value
	if err := drawFittedBoldText(canvas, lokasi, lokasiX, lokasiBaselineY, lokasiMaxWidth, lokasiStartPt); err != nil {
		return nil, fmt.Errorf("failed to draw lokasi: %w", err)
	}

	// deskripsi is the small, bottom-row value
	if err := drawFittedBoldText(canvas, deskripsi, deskripsiX, deskripsiBaselineY, deskripsiMaxWidth, deskripsiStartPt); err != nil {
		return nil, fmt.Errorf("failed to draw deskripsi: %w", err)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, fmt.Errorf("failed to encode label PNG: %w", err)
	}
	return withPhysicalSize(buf.Bytes(), canvasWidth, canvasHeight, 9.0, 3.0)
}

func loadTemplateCanvas() (*image.RGBA, error) {
	data, err := templateFS.ReadFile("assets/label_template.png")
	if err != nil {
		return nil, fmt.Errorf("failed to read embedded template: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode template PNG: %w", err)
	}

	canvas := image.NewRGBA(image.Rect(0, 0, canvasWidth, canvasHeight))
	stddraw.Draw(canvas, canvas.Bounds(), img, image.Point{}, stddraw.Src)
	return canvas, nil
}

func drawQRCode(canvas *image.RGBA, kodeOracle string) error {
	qrPNG, err := qrcode.Encode(kodeOracle, qrcode.Medium, qrBoxSize)
	if err != nil {
		return fmt.Errorf("failed to generate QR code: %w", err)
	}
	qrImg, err := png.Decode(bytes.NewReader(qrPNG))
	if err != nil {
		return fmt.Errorf("failed to decode QR image: %w", err)
	}

	destRect := image.Rect(qrBoxX, qrBoxY, qrBoxX+qrBoxSize, qrBoxY+qrBoxSize)
	stddraw.Draw(canvas, destRect, qrImg, image.Point{}, stddraw.Src)
	return nil
}

// drawCenteredSmallText draws text using the basic bitmap font, centered
// within a given horizontal range. Used for kode_oracle under the QR.
func drawCenteredSmallText(img *image.RGBA, text string, colStart, colEnd, y int) {
	face := basicfont.Face7x13
	textWidth := font.MeasureString(face, text).Ceil()
	colWidth := colEnd - colStart
	x := colStart + (colWidth-textWidth)/2

	drawer := &font.Drawer{
		Dst:  img,
		Src:  black,
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(x), Y: fixed.I(y)},
	}
	drawer.DrawString(text)
}

// ==================== BIG LABEL (10x6cm) ====================

// GenerateDetailLabel composes the bigger 10x6cm label: template background +
// nama_item, deskripsi, kode_oracle, jenis_mesin, lokasi — text only, no QR.
// Returned as PNG bytes with physical size metadata embedded (10x6cm).
func GenerateDetailLabel(kodeOracle, namaItem, deskripsi, jenisMesin, lokasi string) ([]byte, error) {
	canvas, err := loadBigTemplateCanvas()
	if err != nil {
		return nil, err
	}

	fields := []struct {
		text      string
		baselineY int
	}{
		{namaItem, namaItemBaselineY},
		{deskripsi, deskripsiBigBaselineY},
		{kodeOracle, kodeOracleBaselineY},
		{jenisMesin, jenisMesinBaselineY},
		{lokasi, lokasiBigBaselineY},
	}

	for _, f := range fields {
		if err := drawFittedBoldText(canvas, f.text, bigValueX, f.baselineY, bigValueMaxWidth, bigStartPt); err != nil {
			return nil, fmt.Errorf("failed to draw %q: %w", f.text, err)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, fmt.Errorf("failed to encode label PNG: %w", err)
	}
	return withPhysicalSize(buf.Bytes(), bigCanvasWidth, bigCanvasHeight, 10.0, 6.0)
}

func loadBigTemplateCanvas() (*image.RGBA, error) {
	data, err := templateBigFS.ReadFile("assets/bigTemplate.png")
	if err != nil {
		return nil, fmt.Errorf("failed to read embedded big template: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode big template PNG: %w", err)
	}

	canvas := image.NewRGBA(image.Rect(0, 0, bigCanvasWidth, bigCanvasHeight))
	stddraw.Draw(canvas, canvas.Bounds(), img, image.Point{}, stddraw.Src)
	return canvas, nil
}

// ==================== SHARED ====================

// drawFittedBoldText draws text using the embedded bold TTF font, starting at
// (x, baselineY), shrinking the font size until it fits within maxWidth.
func drawFittedBoldText(img *image.RGBA, text string, x, baselineY int, maxWidth int, startPt float64) error {
	pt := startPt

	for {
		face, err := opentype.NewFace(boldFont, &opentype.FaceOptions{
			Size:    pt,
			DPI:     fontDPI,
			Hinting: font.HintingFull,
		})
		if err != nil {
			return fmt.Errorf("failed to create font face: %w", err)
		}

		width := font.MeasureString(face, text).Ceil()
		if width <= maxWidth || pt <= minFontPt {
			drawer := &font.Drawer{
				Dst:  img,
				Src:  black,
				Face: face,
				Dot:  fixed.Point26_6{X: fixed.I(x), Y: fixed.I(baselineY)},
			}
			drawer.DrawString(text)
			face.Close()
			return nil
		}
		face.Close()
		pt -= 1.0
	}
}

// withPhysicalSize injects a PNG pHYs chunk so image viewers/Word/printers
// interpret the image at the correct physical size instead of defaulting to
// 96 DPI (which is what causes inserted labels to appear far too large).
func withPhysicalSize(pngData []byte, pxWidth, pxHeight int, cmWidth, cmHeight float64) ([]byte, error) {
	if len(pngData) < 8 {
		return nil, fmt.Errorf("invalid PNG data")
	}

	sig := pngData[:8]
	rest := pngData[8:]

	ihdrLen := binary.BigEndian.Uint32(rest[0:4])
	ihdrEnd := 8 + int(ihdrLen) + 4 // length(4) + type(4) + data(ihdrLen) + crc(4)
	ihdrChunk := rest[:ihdrEnd]
	afterIHDR := rest[ihdrEnd:]

	ppmX := uint32(math.Round(float64(pxWidth) / (cmWidth / 100)))
	ppmY := uint32(math.Round(float64(pxHeight) / (cmHeight / 100)))

	data := make([]byte, 9)
	binary.BigEndian.PutUint32(data[0:4], ppmX)
	binary.BigEndian.PutUint32(data[4:8], ppmY)
	data[8] = 1 // unit specifier: 1 = meters

	chunkType := []byte("pHYs")
	crc := crc32.ChecksumIEEE(append(chunkType, data...))

	var physChunk bytes.Buffer
	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(data)))
	physChunk.Write(lenBuf)
	physChunk.Write(chunkType)
	physChunk.Write(data)
	crcBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(crcBuf, crc)
	physChunk.Write(crcBuf)

	var out bytes.Buffer
	out.Write(sig)
	out.Write(ihdrChunk)
	out.Write(physChunk.Bytes())
	out.Write(afterIHDR)
	return out.Bytes(), nil
}
