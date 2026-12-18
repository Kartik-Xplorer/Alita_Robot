package modules

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"strings"

	"golang.org/x/image/font"
)

func renderSealWordBoardPNG(g *sealWordGame, solved bool, revealedWord string) ([]byte, error) {
	if err := ensureFonts(); err != nil {
		return nil, err
	}

	wordLen := g.wordLen
	if wordLen < 4 || wordLen > 7 {
		wordLen = 5
	}

	const maxVisibleRows = 14
	startIdx := 0
	if len(g.guesses) > maxVisibleRows {
		startIdx = len(g.guesses) - maxVisibleRows
	}
	visibleGuesses := g.guesses[startIdx:]
	rowCount := max(1, len(visibleGuesses))

	const (
		padX     = 28
		headerH  = 88
		rowStep  = 54
		circleR  = 21
		cellStep = 52
		footerH  = 48
	)

	earlierBannerH := 0
	if startIdx > 0 {
		earlierBannerH = 26
	}
	revealBannerH := 0
	if solved || revealedWord != "" {
		revealBannerH = 34
	}

	gridW := (wordLen-1)*cellStep + circleR*2
	playerColW := 0
	if g.mode != swSolo && len(visibleGuesses) > 0 {
		playerColW = 110
	}
	W := max(360, padX*2+gridW+playerColW)
	H := headerH + earlierBannerH + rowCount*rowStep + revealBannerH + footerH

	img := drawOceanCanvas(W, H,
		color.NRGBA{11, 29, 46, 255}, // #0b1d2e
		color.NRGBA{14, 37, 58, 255}, // #0e253a
		color.NRGBA{9, 23, 38, 255},  // #091726
	)

	fTitle := newFace(fontBold, 26)
	fSub := newFace(fontSemiBold, 16)
	fLetter := newFace(fontBold, 22)
	fSmall := newFace(fontRegular, 14)
	fChip := newFace(fontSemiBold, 13)
	defer func() {
		for _, f := range []font.Face{fTitle, fSub, fLetter, fSmall, fChip} {
			if f != nil {
				_ = f.Close()
			}
		}
	}()

	// Header: "<N>-letter mode" + mode pill + "<G> guesses"
	drawText(img, fTitle, padX, 42, fmt.Sprintf("%d-letter mode", wordLen), color.NRGBA{255, 255, 255, 255})

	modeTag := "Solo"
	switch g.mode {
	case swAll:
		modeTag = "All Crew"
	case swFew:
		modeTag = "Crew"
	}
	tagW := float64(measureTextWidth(fChip, modeTag)) + 24
	drawRoundedGlassPanel(img, float64(W-padX)-tagW, 20, tagW, 26, 13,
		color.NRGBA{14, 165, 233, 52}, color.NRGBA{14, 165, 233, 24}, color.NRGBA{56, 189, 248, 120})
	drawCenteredText(img, fChip, int(float64(W-padX)-tagW/2), 38, modeTag, color.NRGBA{186, 230, 253, 255})

	guessLabel := "guesses"
	if len(g.guesses) == 1 {
		guessLabel = "guess"
	}
	drawText(img, fSub, padX, 70, fmt.Sprintf("%d %s", len(g.guesses), guessLabel), color.NRGBA{186, 230, 253, 220})

	y := headerH
	if startIdx > 0 {
		drawText(img, fSmall, padX, y+16, fmt.Sprintf("... %d earlier guesses", startIdx), color.NRGBA{148, 163, 184, 220})
		y += earlierBannerH
	}

	if len(visibleGuesses) == 0 {
		cy := y + circleR + 4
		for col := 0; col < wordLen; col++ {
			cx := padX + circleR + col*cellStep
			drawCircleFilled(img, float64(cx), float64(cy), float64(circleR), color.NRGBA{44, 66, 87, 180})
			drawCircleFilled(img, float64(cx), float64(cy), float64(circleR)-1.5, color.NRGBA{21, 37, 54, 255})
		}
		y += rowStep
	} else {
		for _, gs := range visibleGuesses {
			cy := y + circleR + 4
			letters := []rune(strings.ToUpper(gs.word))
			marks := []rune(gs.marks)
			for col := 0; col < wordLen; col++ {
				cx := padX + circleR + col*cellStep
				var fillCol, ringCol, textCol color.NRGBA
				mark := 'B'
				if col < len(marks) {
					mark = marks[col]
				}
				switch mark {
				case 'G':
					fillCol = color.NRGBA{16, 59, 45, 255}
					ringCol = color.NRGBA{34, 197, 94, 200}
					textCol = color.NRGBA{74, 222, 128, 255}
				case 'Y':
					fillCol = color.NRGBA{12, 51, 82, 255}
					ringCol = color.NRGBA{14, 165, 233, 210}
					textCol = color.NRGBA{56, 189, 248, 255}
				default:
					fillCol = color.NRGBA{25, 41, 58, 255}
					ringCol = color.NRGBA{51, 65, 85, 190}
					textCol = color.NRGBA{248, 113, 113, 255}
				}
				drawCircleFilled(img, float64(cx), float64(cy), float64(circleR), ringCol)
				drawCircleFilled(img, float64(cx), float64(cy), float64(circleR)-1.6, fillCol)
				ch := "?"
				if col < len(letters) {
					ch = string(letters[col])
				}
				drawCenteredText(img, fLetter, cx, cy+8, ch, textCol)
			}
			if playerColW > 0 {
				name := truncateRunes(sanitizeRenderText(fontRegular, gs.by, "Sailor"), 11)
				drawText(img, fSmall, padX+gridW+16, cy+5, name, color.NRGBA{148, 163, 184, 220})
			}
			y += rowStep
		}
	}

	if solved {
		drawText(img, fSub, padX, y+22, fmt.Sprintf("Solved! Word: %s", strings.ToUpper(g.target)), color.NRGBA{74, 222, 128, 255})
		y += revealBannerH
	} else if revealedWord != "" {
		drawText(img, fSub, padX, y+22, fmt.Sprintf("Answer: %s", strings.ToUpper(revealedWord)), color.NRGBA{248, 113, 113, 255})
		y += revealBannerH
	}

	// Footer legend
	drawText(img, fSmall, padX, y+26, "Green = exact  ·  Blue = wrong spot  ·  Red = miss", color.NRGBA{148, 163, 184, 210})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
