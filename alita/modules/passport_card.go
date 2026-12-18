package modules

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/divkix/Alita_Robot/alita/db/crew"
)

//go:embed assets/Inter-Regular.ttf
var interRegularTTF []byte

//go:embed assets/Inter-SemiBold.ttf
var interSemiBoldTTF []byte

//go:embed assets/Inter-Bold.ttf
var interBoldTTF []byte

type passportRenderInput struct {
	Stats       *crew.PassportStats
	GroupTitle  string
	WarnCount   int
	MaxWarns    int
	AvatarBytes []byte
}

var (
	fontParseOnce sync.Once
	fontRegular   *opentype.Font
	fontSemiBold  *opentype.Font
	fontBold      *opentype.Font
	fontParseErr  error
)

func ensureFonts() error {
	fontParseOnce.Do(func() {
		fontRegular, fontParseErr = opentype.Parse(interRegularTTF)
		if fontParseErr != nil {
			return
		}
		fontSemiBold, fontParseErr = opentype.Parse(interSemiBoldTTF)
		if fontParseErr != nil {
			return
		}
		fontBold, fontParseErr = opentype.Parse(interBoldTTF)
	})
	return fontParseErr
}

func newFace(f *opentype.Font, size float64) font.Face {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	return face
}

func blendPixel(img *image.RGBA, x, y int, c color.NRGBA) {
	if !image.Pt(x, y).In(img.Bounds()) || c.A == 0 {
		return
	}
	dst := img.RGBAAt(x, y)
	sa := float64(c.A) / 255.0
	inv := 1.0 - sa
	r := uint8(math.Min(255, float64(c.R)*sa+float64(dst.R)*inv))
	g := uint8(math.Min(255, float64(c.G)*sa+float64(dst.G)*inv))
	b := uint8(math.Min(255, float64(c.B)*sa+float64(dst.B)*inv))
	img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
}

func lerpColor(a, b color.NRGBA, t float64) color.NRGBA {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	return color.NRGBA{
		R: uint8(float64(a.R) + (float64(b.R)-float64(a.R))*t),
		G: uint8(float64(a.G) + (float64(b.G)-float64(a.G))*t),
		B: uint8(float64(a.B) + (float64(b.B)-float64(a.B))*t),
		A: uint8(float64(a.A) + (float64(b.A)-float64(a.A))*t),
	}
}

func drawOceanCanvas(w, h int, c1, c2, c3 color.NRGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := (float64(x)/float64(w)*0.65 + float64(y)/float64(h)*0.35)
			var col color.NRGBA
			if t < 0.45 {
				col = lerpColor(c1, c2, t/0.45)
			} else {
				col = lerpColor(c2, c3, (t-0.45)/0.55)
			}
			img.SetRGBA(x, y, color.RGBA{R: col.R, G: col.G, B: col.B, A: 255})
		}
	}

	// Soft ice-blue radial glows
	addRadialGlow(img, float64(w)*0.15, float64(h)*0.18, float64(w)*0.28, color.NRGBA{125, 211, 252, 72})
	addRadialGlow(img, float64(w)*0.84, float64(h)*0.82, float64(w)*0.30, color.NRGBA{186, 230, 253, 55})

	// Subtle top glossy curve sheen
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			u := float64(x) / float64(w)
			waveY := float64(h) * (0.34 - 0.12*math.Sin(u*math.Pi*1.35))
			if float64(y) < waveY {
				blendPixel(img, x, y, color.NRGBA{255, 255, 255, 20})
			}
		}
	}
	return img
}

func addRadialGlow(img *image.RGBA, cx, cy, radius float64, c color.NRGBA) {
	x0 := max(0, int(cx-radius))
	y0 := max(0, int(cy-radius))
	x1 := min(img.Bounds().Dx()-1, int(cx+radius))
	y1 := min(img.Bounds().Dy()-1, int(cy+radius))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dist := math.Hypot(float64(x)-cx, float64(y)-cy)
			if dist < radius {
				falloff := math.Pow(1.0-dist/radius, 1.8)
				col := c
				col.A = uint8(float64(c.A) * falloff)
				blendPixel(img, x, y, col)
			}
		}
	}
}

func roundedRectAlpha(dx, dy, hw, hh, r float64) float64 {
	qx := math.Abs(dx) - (hw - r)
	qy := math.Abs(dy) - (hh - r)
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
	if out <= -0.75 {
		return 1
	}
	if out >= 0.75 {
		return 0
	}
	return 0.5 - out/1.5
}

func drawRoundedGlassPanel(img *image.RGBA, x, y, w, h, radius float64, fillTop, fillBot, border color.NRGBA) {
	cx := x + w/2
	cy := y + h/2
	hw := w / 2
	hh := h / 2

	x0 := max(0, int(x)-2)
	y0 := max(0, int(y)-2)
	x1 := min(img.Bounds().Dx()-1, int(x+w)+2)
	y1 := min(img.Bounds().Dy()-1, int(y+h)+2)

	for py := y0; py <= y1; py++ {
		t := (float64(py) - y) / math.Max(1, h)
		fill := lerpColor(fillTop, fillBot, t)
		for px := x0; px <= x1; px++ {
			alpha := roundedRectAlpha(float64(px)-cx, float64(py)-cy, hw, hh, radius)
			if alpha <= 0 {
				continue
			}
			c := fill
			c.A = uint8(float64(fill.A) * alpha)
			blendPixel(img, px, py, c)

			// 1.2px specular border
			innerAlpha := roundedRectAlpha(float64(px)-cx, float64(py)-cy, hw-1.3, hh-1.3, math.Max(0, radius-1.3))
			edgeAlpha := alpha - innerAlpha
			if edgeAlpha > 0 && border.A > 0 {
				bc := border
				bc.A = uint8(float64(border.A) * edgeAlpha)
				blendPixel(img, px, py, bc)
			}
		}
	}
}

func drawArc(img *image.RGBA, cx, cy, r, thickness, startDeg, endDeg float64, cStart, cEnd color.NRGBA) {
	outer := r + thickness/2
	inner := r - thickness/2
	x0 := max(0, int(cx-outer-3))
	y0 := max(0, int(cy-outer-3))
	x1 := min(img.Bounds().Dx()-1, int(cx+outer+3))
	y1 := min(img.Bounds().Dy()-1, int(cy+outer+3))

	span := endDeg - startDeg
	if span <= 0 {
		return
	}

	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			if dist < inner-1 || dist > outer+1 {
				continue
			}
			ang := math.Atan2(dy, dx) * 180 / math.Pi
			if ang < 0 {
				ang += 360
			}
			if ang < startDeg {
				ang += 360
			}
			if ang < startDeg || ang > endDeg {
				continue
			}

			// Anti-aliased radial edge
			aa := 1.0
			if dist < inner {
				aa = math.Max(0, 1.0-(inner-dist))
			} else if dist > outer {
				aa = math.Max(0, 1.0-(dist-outer))
			}
			t := (ang - startDeg) / span
			col := lerpColor(cStart, cEnd, t)
			col.A = uint8(float64(col.A) * aa)
			blendPixel(img, x, y, col)
		}
	}
}

func drawLine(img *image.RGBA, x1, y1, x2, y2, width float64, col color.NRGBA) {
	steps := int(math.Ceil(math.Hypot(x2-x1, y2-y1))) * 2
	if steps < 1 {
		steps = 1
	}
	half := width / 2
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		px := x1 + (x2-x1)*t
		py := y1 + (y2-y1)*t
		for dy := -int(half + 1); dy <= int(half+1); dy++ {
			for dx := -int(half + 1); dx <= int(half+1); dx++ {
				d := math.Hypot(float64(dx), float64(dy))
				if d <= half+0.6 {
					aa := 1.0
					if d > half-0.4 {
						aa = math.Max(0, 1.0-(d-(half-0.4)))
					}
					c := col
					c.A = uint8(float64(col.A) * aa)
					blendPixel(img, int(px)+dx, int(py)+dy, c)
				}
			}
		}
	}
}

func drawCircleFilled(img *image.RGBA, cx, cy, r float64, col color.NRGBA) {
	x0 := max(0, int(cx-r-2))
	y0 := max(0, int(cy-r-2))
	x1 := min(img.Bounds().Dx()-1, int(cx+r+2))
	y1 := min(img.Bounds().Dy()-1, int(cy+r+2))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy)
			if d <= r+0.7 {
				aa := 1.0
				if d > r-0.5 {
					aa = math.Max(0, 1.0-(d-(r-0.5))/1.2)
				}
				c := col
				c.A = uint8(float64(col.A) * aa)
				blendPixel(img, x, y, c)
			}
		}
	}
}

func drawText(img *image.RGBA, face font.Face, x, y int, text string, col color.NRGBA) {
	if face == nil || text == "" {
		return
	}
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(text)
}

func measureTextWidth(face font.Face, text string) int {
	if face == nil {
		return 0
	}
	return font.MeasureString(face, text).Round()
}

func drawCenteredText(img *image.RGBA, face font.Face, cx, y int, text string, col color.NRGBA) {
	w := measureTextWidth(face, text)
	drawText(img, face, cx-w/2, y, text, col)
}

func iconPt(ox, oy, size, vx, vy float64) (float64, float64) {
	return ox + (vx/24.0)*size, oy + (vy/24.0)*size
}

func drawIconPolyline(img *image.RGBA, ox, oy, size float64, pts [][2]float64, stroke float64, col color.NRGBA) {
	if len(pts) < 2 {
		return
	}
	for i := 0; i < len(pts)-1; i++ {
		x1, y1 := iconPt(ox, oy, size, pts[i][0], pts[i][1])
		x2, y2 := iconPt(ox, oy, size, pts[i+1][0], pts[i+1][1])
		drawLine(img, x1, y1, x2, y2, stroke, col)
	}
}

func drawIconShieldCheck(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{12, 21.5}, {18.5, 17.5}, {19, 11}, {19, 5.5}, {12, 2.5}, {5, 5.5}, {5, 11}, {5.5, 17.5}, {12, 21.5},
	}, 1.7, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{9, 12}, {11, 14.2}, {15.5, 9.5},
	}, 1.7, col)
}

func drawIconGlobe(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	cx, cy := iconPt(ox, oy, size, 12, 12)
	drawArc(img, cx, cy, (9.5/24.0)*size, 1.6, 0, 360, col, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{2.5, 12}, {21.5, 12}}, 1.5, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{12, 2.5}, {15.5, 7}, {15.5, 17}, {12, 21.5}, {8.5, 17}, {8.5, 7}, {12, 2.5},
	}, 1.5, col)
}

func drawIconBubble(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{20.5, 14.5}, {18.5, 16.5}, {7.5, 16.5}, {3.5, 20.5}, {3.5, 5.5}, {5.5, 3.5}, {18.5, 3.5}, {20.5, 5.5}, {20.5, 14.5},
	}, 1.6, col)
}

func drawIconTrophy(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{6.5, 3}, {17.5, 3}, {17.5, 9}, {14.5, 13}, {9.5, 13}, {6.5, 9}, {6.5, 3},
	}, 1.6, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{6.5, 5}, {3.5, 5}, {3.5, 8.5}, {6.5, 9.5}}, 1.5, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{17.5, 5}, {20.5, 5}, {20.5, 8.5}, {17.5, 9.5}}, 1.5, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{12, 13}, {12, 19.5}}, 1.6, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{7, 20}, {17, 20}}, 1.6, col)
}

func drawIconType(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{{4, 7}, {4, 4}, {20, 4}, {20, 7}}, 1.6, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{12, 4}, {12, 20}}, 1.6, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{8.5, 20}, {15.5, 20}}, 1.6, col)
}

func drawIconAward(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	cx, cy := iconPt(ox, oy, size, 12, 8.5)
	drawArc(img, cx, cy, (5.5/24.0)*size, 1.6, 0, 360, col, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{9, 13.5}, {7.5, 21.5}, {12, 19}, {16.5, 21.5}, {15, 13.5}}, 1.6, col)
}

func drawIconCompass(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	cx, cy := iconPt(ox, oy, size, 12, 12)
	drawArc(img, cx, cy, (9.5/24.0)*size, 1.6, 0, 360, col, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{16.2, 7.8}, {14.1, 14.1}, {7.8, 16.2}, {9.9, 9.9}, {16.2, 7.8}}, 1.5, col)
}

func drawIconFlame(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{12, 2.5}, {16.5, 8.5}, {18.5, 13}, {16.5, 18.5}, {12, 21}, {7.5, 18.5}, {5.5, 13}, {8.5, 9}, {12, 2.5},
	}, 1.6, col)
	drawIconPolyline(img, ox, oy, size, [][2]float64{{12, 13}, {14, 16}, {12, 19}, {10, 16}, {12, 13}}, 1.4, col)
}

func drawIconHeart(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{12, 20.5}, {4.5, 13.5}, {3.5, 8.5}, {6.5, 5}, {10, 5.5}, {12, 8}, {14, 5.5}, {17.5, 5}, {20.5, 8.5}, {19.5, 13.5}, {12, 20.5},
	}, 1.6, col)
}

func drawIconZap(img *image.RGBA, ox, oy, size float64, col color.NRGBA) {
	drawIconPolyline(img, ox, oy, size, [][2]float64{
		{13, 2.5}, {4.5, 13.5}, {11.5, 13.5}, {10.5, 21.5}, {19.5, 10.5}, {12.5, 10.5}, {13, 2.5},
	}, 1.6, col)
}

func drawAvatarCircle(img *image.RGBA, cx, cy, r int, avatarBytes []byte, fallbackLetter string, boldFace font.Face) {
	// Crisp white border ring
	ringW := 3
	if r <= 20 {
		ringW = 2
	}
	drawCircleFilled(img, float64(cx), float64(cy), float64(r+ringW), color.NRGBA{255, 255, 255, 215})
	drawCircleFilled(img, float64(cx), float64(cy), float64(r), color.NRGBA{14, 116, 174, 255})

	if len(avatarBytes) > 0 {
		if src, _, err := image.Decode(bytes.NewReader(avatarBytes)); err == nil {
			sb := src.Bounds()
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					if float64(dx*dx+dy*dy) <= float64(r*r) {
						sx := sb.Min.X + (dx+r)*sb.Dx()/(2*r+1)
						sy := sb.Min.Y + (dy+r)*sb.Dy()/(2*r+1)
						r32, g32, b32, _ := src.At(sx, sy).RGBA()
						img.SetRGBA(cx+dx, cy+dy, color.RGBA{
							R: uint8(r32 >> 8),
							G: uint8(g32 >> 8),
							B: uint8(b32 >> 8),
							A: 255,
						})
					}
				}
			}
			return
		}
	}

	if fallbackLetter == "" {
		fallbackLetter = "S"
	}
	yOffset := max(6, r/4)
	drawCenteredText(img, boldFace, cx, cy+yOffset, strings.ToUpper(fallbackLetter), color.NRGBA{255, 255, 255, 255})
}

func formatCompactNum(n int64) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000.0)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000.0)
	}
	return formatCommaInt(n)
}

func formatCommaInt(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	rem := len(s) % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
	}
	for i := rem; i < len(s); i += 3 {
		if len(out) > 0 {
			out = append(out, ',')
		}
		out = append(out, s[i:i+3]...)
	}
	return string(out)
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}

func sanitizeRenderText(f *opentype.Font, s, fallback string) string {
	if f == nil {
		if strings.TrimSpace(s) == "" {
			return fallback
		}
		return strings.TrimSpace(s)
	}
	var buf sfnt.Buffer
	var out strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == '\uFE0F' || r == '\uFE0E' || r == '\u200D' {
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' {
			if out.Len() > 0 && !prevSpace {
				out.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		idx, err := f.GlyphIndex(&buf, r)
		if err != nil || idx == 0 {
			continue
		}
		out.WriteRune(r)
		prevSpace = false
	}
	cleaned := strings.TrimSpace(out.String())
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

func pluralGroupLabel(n int) string {
	if n == 1 {
		return "1 group"
	}
	return fmt.Sprintf("%d groups", n)
}

func renderPassportPNG(in passportRenderInput) ([]byte, error) {
	if err := ensureFonts(); err != nil {
		return nil, err
	}

	const W, H = 1200, 396
	img := drawOceanCanvas(W, H,
		color.NRGBA{14, 165, 233, 255}, // #0ea5e9
		color.NRGBA{2, 132, 199, 255},  // #0284c7
		color.NRGBA{12, 74, 110, 255},  // #0c4a6e
	)

	// Faces (Inter Regular, SemiBold, Bold)
	fHero := newFace(fontBold, 62)
	fTitle := newFace(fontBold, 32)
	fSub := newFace(fontSemiBold, 20)
	fNum := newFace(fontBold, 26)
	fSmall := newFace(fontRegular, 17)
	fChip := newFace(fontSemiBold, 16)
	fMono := newFace(fontSemiBold, 17)
	defer func() {
		for _, f := range []font.Face{fHero, fTitle, fSub, fNum, fSmall, fChip, fMono} {
			if f != nil {
				_ = f.Close()
			}
		}
	}()

	// Left Speedometer Gauge (clearly displays Group Rank!)
	const cx, cy, r = 224.0, 176.0, 110.0
	const startDeg, totalDeg = 155.0, 230.0
	rawPct := float64(in.Stats.Rank.ProgressPct) / 100.0
	pct := rawPct
	if pct < 0.05 {
		pct = 0.05
	}
	endDeg := startDeg + totalDeg*pct

	drawArc(img, cx, cy, r+20, 2.5, startDeg, startDeg+totalDeg, color.NRGBA{255, 255, 255, 95}, color.NRGBA{255, 255, 255, 95})
	drawArc(img, cx, cy, r, 32, startDeg, startDeg+totalDeg, color.NRGBA{255, 255, 255, 45}, color.NRGBA{255, 255, 255, 45})
	drawArc(img, cx, cy, r, 32, startDeg, endDeg, color.NRGBA{224, 242, 254, 150}, color.NRGBA{255, 255, 255, 245})

	// Gauge Ticks
	for i := 0; i <= 14; i++ {
		deg := (startDeg + totalDeg*float64(i)/14.0) * math.Pi / 180.0
		x1 := cx + (r-14)*math.Cos(deg)
		y1 := cy + (r-14)*math.Sin(deg)
		x2 := cx + (r-4)*math.Cos(deg)
		y2 := cy + (r-4)*math.Sin(deg)
		drawLine(img, x1, y1, x2, y2, 2.0, color.NRGBA{255, 255, 255, 130})
	}
	// Proportional sparkles only when arc is long enough not to crowd the needle
	if numSparkles := int(rawPct * 14); numSparkles >= 2 {
		for i := 0; i < numSparkles; i++ {
			deg := (startDeg + totalDeg*pct*(0.15+float64(i)/float64(numSparkles)*0.72)) * math.Pi / 180.0
			rad := r + float64((i*5)%15-7)
			drawCircleFilled(img, cx+rad*math.Cos(deg), cy+rad*math.Sin(deg), 2.0, color.NRGBA{255, 255, 255, 200})
		}
	}
	// Needle
	nRad := endDeg * math.Pi / 180.0
	drawLine(img, cx+(r-18)*math.Cos(nRad), cy+(r-18)*math.Sin(nRad), cx+(r+18)*math.Cos(nRad), cy+(r+18)*math.Sin(nRad), 4.0, color.NRGBA{255, 255, 255, 255})

	rankText := fmt.Sprintf("#%d", in.Stats.GroupRank)
	ofText := fmt.Sprintf("OF %d IN GROUP", max(1, in.Stats.GroupTotal))
	drawCenteredText(img, fHero, int(cx), int(cy)-2, rankText, color.NRGBA{255, 255, 255, 255})
	drawCenteredText(img, fSmall, int(cx), int(cy)+30, ofText, color.NRGBA{224, 242, 254, 235})

	// Right Identity Zone (x=456..1148)
	cleanName := sanitizeRenderText(fontBold, in.Stats.DisplayName, "Sailor")
	cleanGroup := sanitizeRenderText(fontSemiBold, in.GroupTitle, "This Harbour")

	firstLetter := "S"
	if rns := []rune(cleanName); len(rns) > 0 {
		firstLetter = string(rns[0])
	}
	drawAvatarCircle(img, 494, 78, 38, in.AvatarBytes, firstLetter, fTitle)

	nameStr := truncateRunes(cleanName, 20)
	drawText(img, fTitle, 550, 72, nameStr, color.NRGBA{255, 255, 255, 255})

	subStr := truncateRunes(cleanGroup, 28)
	if in.Stats.Username != "" {
		subStr = fmt.Sprintf("@%s · %s", sanitizeRenderText(fontSemiBold, in.Stats.Username, ""), subStr)
	}
	drawText(img, fMono, 550, 102, subStr, color.NRGBA{224, 242, 254, 220})

	// Warning Shield Pill (Top Right)
	warnPillText := fmt.Sprintf("%d/%d Warn", in.WarnCount, max(1, in.MaxWarns))
	drawRoundedGlassPanel(img, 994, 52, 154, 38, 19,
		color.NRGBA{255, 255, 255, 45}, color.NRGBA{255, 255, 255, 28}, color.NRGBA{255, 255, 255, 85})
	drawIconShieldCheck(img, 1012, 62, 18, color.NRGBA{167, 243, 208, 255})
	drawText(img, fChip, 1038, 77, warnPillText, color.NRGBA{255, 255, 255, 255})

	// Global vs Local Split Story
	localText := fmt.Sprintf("%s this chat", formatCompactNum(in.Stats.ChatMessages))
	drawIconGlobe(img, 456, 151, 20, color.NRGBA{224, 242, 254, 235})
	drawText(img, fNum, 484, 170, formatCompactNum(in.Stats.GlobalMessages), color.NRGBA{255, 255, 255, 255})
	wGlob := measureTextWidth(fNum, formatCompactNum(in.Stats.GlobalMessages))
	drawText(img, fSmall, 484+wGlob+10, 170, fmt.Sprintf("global · %s", pluralGroupLabel(max(1, in.Stats.ActiveGroups))), color.NRGBA{224, 242, 254, 225})

	wLoc := measureTextWidth(fSmall, localText)
	drawIconBubble(img, float64(1148-wLoc-26), 153, 18, color.NRGBA{224, 242, 254, 235})
	drawText(img, fSmall, 1148-wLoc, 170, localText, color.NRGBA{255, 255, 255, 245})

	// Two-tone Split Capsule Bar
	barX, barY, barW, barH := 456.0, 190.0, 692.0, 16.0
	drawRoundedGlassPanel(img, barX, barY, barW, barH, 8,
		color.NRGBA{255, 255, 255, 55}, color.NRGBA{255, 255, 255, 40}, color.NRGBA{255, 255, 255, 80})
	if in.Stats.GlobalMessages > 0 {
		localShare := float64(in.Stats.ChatMessages) / float64(in.Stats.GlobalMessages)
		if localShare < 0.08 {
			localShare = 0.08
		}
		if localShare > 0.92 {
			localShare = 0.92
		}
		otherW := (barW - 6) * (1.0 - localShare)
		localW := (barW - 6) * localShare
		drawRoundedGlassPanel(img, barX+3, barY+3, otherW, barH-6, 5,
			color.NRGBA{255, 255, 255, 235}, color.NRGBA{224, 242, 254, 220}, color.NRGBA{255, 255, 255, 0})
		drawRoundedGlassPanel(img, barX+3+otherW+2, barY+3, localW-2, barH-6, 5,
			color.NRGBA{125, 211, 252, 255}, color.NRGBA{56, 189, 248, 255}, color.NRGBA{255, 255, 255, 0})
	}

	// 3 Clean Equal-Width Frosted Achievement Pills with Vector Icons
	winsChip := fmt.Sprintf("%d Wins (%d here)", in.Stats.GlobalWins, in.Stats.ChatWins)
	wordChip := "Best: —"
	if in.Stats.LongestWord != "" {
		wordChip = truncateRunes(sanitizeRenderText(fontSemiBold, in.Stats.LongestWord, ""), 12)
	}
	secretsChip := fmt.Sprintf("%d Titles · %d Rare", in.Stats.SecretsTitles, in.Stats.SecretsRare)

	type iconChip struct {
		label string
		draw  func(*image.RGBA, float64, float64, float64, color.NRGBA)
	}
	chips := []iconChip{
		{label: winsChip, draw: drawIconTrophy},
		{label: wordChip, draw: drawIconType},
		{label: secretsChip, draw: drawIconAward},
	}
	const chipW, chipGap = 220.0, 16.0
	const iconSz, iconGap = 18.0, 8.0
	chipX := 456.0
	for _, ch := range chips {
		drawRoundedGlassPanel(img, chipX, 236, chipW, 44, 22,
			color.NRGBA{255, 255, 255, 45}, color.NRGBA{255, 255, 255, 26}, color.NRGBA{255, 255, 255, 80})
		tw := float64(measureTextWidth(fChip, ch.label))
		startX := chipX + (chipW-(iconSz+iconGap+tw))/2.0
		ch.draw(img, startX, 249, iconSz, color.NRGBA{224, 242, 254, 255})
		drawText(img, fChip, int(startX+iconSz+iconGap), 264, ch.label, color.NRGBA{255, 255, 255, 255})
		chipX += chipW + chipGap
	}

	// Bottom Milky Frosted Telemetry Strip (4 distinct metrics, no speedometer duplication)
	drawRoundedGlassPanel(img, 0, 318, float64(W), 78, 0,
		color.NRGBA{255, 255, 255, 58}, color.NRGBA{255, 255, 255, 32}, color.NRGBA{255, 255, 255, 95})

	rankSub := fmt.Sprintf("%s pts · Next: %s", formatCommaInt(in.Stats.GlobalPoints), in.Stats.Rank.NextTitle)
	if in.Stats.Rank.MaxRank {
		rankSub = fmt.Sprintf("%s pts · Max Rank", formatCommaInt(in.Stats.GlobalPoints))
	}

	type footerStat struct {
		x     int
		title string
		sub   string
		draw  func(*image.RGBA, float64, float64, float64, color.NRGBA)
	}
	footerStats := []footerStat{
		{
			x:     44,
			title: fmt.Sprintf("%s · LVL %d", in.Stats.Rank.Title, in.Stats.Rank.Level),
			sub:   rankSub,
			draw:  drawIconCompass,
		},
		{
			x:     388,
			title: fmt.Sprintf("%dd Streak", in.Stats.CurrentStreak),
			sub:   fmt.Sprintf("Best: %dd · %d daily", in.Stats.BestStreak, in.Stats.DailyClaims),
			draw:  drawIconFlame,
		},
		{
			x:     668,
			title: fmt.Sprintf("%d Kudos", in.Stats.KudosReceived),
			sub:   fmt.Sprintf("%d in this chat", in.Stats.ChatKudos),
			draw:  drawIconHeart,
		},
		{
			x:     938,
			title: fmt.Sprintf("%d Duel Wins", in.Stats.DuelWins),
			sub:   fmt.Sprintf("%d in this chat", in.Stats.ChatDuelWins),
			draw:  drawIconZap,
		},
	}

	for i, fs := range footerStats {
		if i > 0 {
			drawLine(img, float64(fs.x-24), 334, float64(fs.x-24), 382, 1.2, color.NRGBA{255, 255, 255, 48})
		}
		fs.draw(img, float64(fs.x), 334, 20, color.NRGBA{224, 242, 254, 245})
		drawText(img, fSub, fs.x+28, 352, fs.title, color.NRGBA{255, 255, 255, 255})
		drawText(img, fSmall, fs.x+28, 376, fs.sub, color.NRGBA{224, 242, 254, 210})
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderCrewboardPNG(groupTitle string, entries []crew.CrewboardEntry, totalMembers int64, avatars map[int64][]byte) ([]byte, error) {
	if err := ensureFonts(); err != nil {
		return nil, err
	}

	const W, H = 1200, 540
	img := drawOceanCanvas(W, H,
		color.NRGBA{14, 165, 233, 255}, // #0ea5e9
		color.NRGBA{2, 132, 199, 255},  // #0284c7
		color.NRGBA{12, 74, 110, 255},  // #0c4a6e
	)

	fHead := newFace(fontBold, 26)
	fTitle := newFace(fontBold, 32)
	fRow := newFace(fontSemiBold, 20)
	fSemi := newFace(fontSemiBold, 17)
	fSmall := newFace(fontRegular, 17)
	defer func() {
		for _, f := range []font.Face{fHead, fTitle, fRow, fSemi, fSmall} {
			if f != nil {
				_ = f.Close()
			}
		}
	}()

	// Left Glossy #1 Spotlight Card (milky frosted glass matching Passport)
	drawRoundedGlassPanel(img, 36, 36, 400, 468, 28,
		color.NRGBA{255, 255, 255, 58}, color.NRGBA{12, 74, 110, 48}, color.NRGBA{255, 255, 255, 100})
	drawText(img, fHead, 66, 86, "CREWBOARD", color.NRGBA{255, 255, 255, 255})
	drawText(img, fSmall, 66, 114, truncateRunes(sanitizeRenderText(fontRegular, groupTitle, "This Harbour"), 26), color.NRGBA{240, 249, 255, 235})

	if len(entries) > 0 {
		top := entries[0]
		topName := sanitizeRenderText(fontBold, top.DisplayName, "Sailor")
		firstChar := "S"
		if rns := []rune(topName); len(rns) > 0 {
			firstChar = string(rns[0])
		}
		var topAvatar []byte
		if avatars != nil {
			topAvatar = avatars[top.UserID]
		}
		drawAvatarCircle(img, 108, 212, 42, topAvatar, firstChar, fHead)

		drawText(img, fSemi, 170, 196, "RANK #01 · TOP SAILOR", color.NRGBA{224, 242, 254, 250})
		drawText(img, fTitle, 170, 234, truncateRunes(topName, 14), color.NRGBA{255, 255, 255, 255})
		drawText(img, fSemi, 66, 304, fmt.Sprintf("%s pts  ·  %d wins", formatCommaInt(top.Points), top.Wins), color.NRGBA{255, 255, 255, 245})
		drawText(img, fSmall, 66, 336, top.RankTitle, color.NRGBA{224, 242, 254, 235})

		drawRoundedGlassPanel(img, 66, 412, 340, 56, 16,
			color.NRGBA{255, 255, 255, 48}, color.NRGBA{255, 255, 255, 24}, color.NRGBA{255, 255, 255, 88})
		drawText(img, fSmall, 88, 446, "Messages", color.NRGBA{240, 249, 255, 240})
		mStr := formatCommaInt(top.Messages)
		drawText(img, fRow, 384-measureTextWidth(fRow, mStr), 446, mStr, color.NRGBA{255, 255, 255, 255})
	} else {
		drawText(img, fSmall, 66, 260, "No activity recorded yet.", color.NRGBA{240, 249, 255, 235})
	}

	// Right Frosted Pill Rows (Top 7 with circular avatars)
	drawText(img, fSmall, 476, 62, "RANK · SAILOR", color.NRGBA{240, 249, 255, 220})
	hdrRight := "MSGS       PTS"
	drawText(img, fSmall, 1136-measureTextWidth(fSmall, hdrRight), 62, hdrRight, color.NRGBA{240, 249, 255, 220})

	limit := min(7, len(entries))
	for i := 0; i < limit; i++ {
		e := entries[i]
		ry := 84 + i*60
		drawRoundedGlassPanel(img, 464, float64(ry), 700, 48, 24,
			color.NRGBA{255, 255, 255, 46}, color.NRGBA{255, 255, 255, 24}, color.NRGBA{255, 255, 255, 82})
		drawText(img, fSemi, 490, ry+30, fmt.Sprintf("%02d", e.Position), color.NRGBA{224, 242, 254, 255})

		rowName := sanitizeRenderText(fontSemiBold, e.DisplayName, "Sailor")
		letter := "S"
		if rns := []rune(rowName); len(rns) > 0 {
			letter = string(rns[0])
		}
		var rowAvatar []byte
		if avatars != nil {
			rowAvatar = avatars[e.UserID]
		}
		drawAvatarCircle(img, 542, ry+24, 16, rowAvatar, letter, fSemi)

		drawText(img, fRow, 574, ry+31, truncateRunes(rowName, 18), color.NRGBA{255, 255, 255, 255})

		msgsStr := formatCompactNum(e.Messages)
		ptsStr := formatCommaInt(e.Points)
		drawText(img, fSemi, 1020-measureTextWidth(fSemi, msgsStr), ry+30, msgsStr, color.NRGBA{240, 249, 255, 235})
		drawText(img, fRow, 1136-measureTextWidth(fRow, ptsStr), ry+31, ptsStr, color.NRGBA{255, 255, 255, 255})
	}

	footer := fmt.Sprintf("Group Only · %d tracked sailors · Powered by @sealchats", totalMembers)
	drawText(img, fSmall, 476, 520, footer, color.NRGBA{224, 242, 254, 215})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
