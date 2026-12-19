package modules

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"golang.org/x/image/font"

	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

type shipPerson struct {
	ID     int64
	Name   string
	Avatar []byte
}

func computeShipScoreAndVerdict(id1, id2 int64, name1, name2 string) (pct int, coupleName string, verdict string) {
	a, b := id1, id2
	if a > b {
		a, b = b, a
	}
	day := time.Now().UTC().Format("2006-01-02")
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%d:%d:%s", a, b, day)
	pct = int(h.Sum32() % 101)

	switch {
	case pct >= 90:
		verdict = "Soulmates of the Deep"
	case pct >= 75:
		verdict = "Smooth Sailing"
	case pct >= 55:
		verdict = "Good Catch"
	case pct >= 35:
		verdict = "Choppy Waters"
	default:
		verdict = "Shipwrecked"
	}
	return pct, "", verdict
}

func shipPhase(p int) string {
	switch {
	case p <= 20:
		return "Distant Orbits"
	case p <= 45:
		return "Gravitational Pull"
	case p <= 75:
		return "Converging Fields"
	case p <= 94:
		return "Shared Territory"
	default:
		return "Total Eclipse"
	}
}

func renderShipPNG(p1, p2 shipPerson, pct int, _ string, verdict string) ([]byte, error) {
	if err := ensureFonts(); err != nil {
		return nil, err
	}
	p := pct
	if p < 0 {
		p = 0
	} else if p > 100 {
		p = 100
	}
	if strings.TrimSpace(verdict) == "" {
		switch {
		case p >= 90:
			verdict = "Soulmates of the Deep"
		case p >= 75:
			verdict = "Smooth Sailing"
		case p >= 55:
			verdict = "Good Catch"
		case p >= 35:
			verdict = "Choppy Waters"
		default:
			verdict = "Shipwrecked"
		}
	}

	// Exact same dimensions & luminous frosted-ocean system as /rank (1200x396).
	const W, H = 1200, 396
	img := drawOceanCanvas(W, H,
		color.NRGBA{14, 165, 233, 255}, // #0ea5e9
		color.NRGBA{2, 132, 199, 255},  // #0284c7
		color.NRGBA{12, 74, 110, 255},  // #0c4a6e
	)

	// Faces (identical hierarchy to passport_card.go)
	fHero := newFace(fontBold, 52)
	fTitle := newFace(fontBold, 28)
	fSub := newFace(fontSemiBold, 20)
	fSmall := newFace(fontRegular, 17)
	fChip := newFace(fontSemiBold, 16)
	fMicro := newFace(fontSemiBold, 13)
	defer func() {
		for _, f := range []font.Face{fHero, fTitle, fSub, fSmall, fChip, fMicro} {
			if f != nil {
				_ = f.Close()
			}
		}
	}()

	white := color.NRGBA{255, 255, 255, 255}
	ice := color.NRGBA{224, 242, 254, 235}
	iceDim := color.NRGBA{224, 242, 254, 210}

	cleanA := truncateRunes(sanitizeRenderText(fontBold, p1.Name, "Sailor 1"), 16)
	cleanB := truncateRunes(sanitizeRenderText(fontBold, p2.Name, "Sailor 2"), 16)
	initA, initB := "A", "B"
	if r := []rune(cleanA); len(r) > 0 {
		initA = string(r[0])
	}
	if r := []rune(cleanB); len(r) > 0 {
		initB = string(r[0])
	}

	// Clean outer coordinates where horizontal connection bridges snap flush to rims
	const (
		leftAvX, rightAvX, avY, avR = 210.0, 990.0, 136.0, 58.0
		cx, cy, r                   = 600.0, 166.0, 112.0
		outerArcR                   = r + 19.0
	)
	gaugeEdgeDX := math.Sqrt(outerArcR*outerArcR - (cy-avY)*(cy-avY))
	lStartX, lEndX := leftAvX+avR+3.0, cx-gaugeEdgeDX
	rStartX, rEndX := rightAvX-avR-3.0, cx+gaugeEdgeDX

	rawPct := float64(p) / 100.0

	// Symmetric luminous connection bridges linking both avatars straight into the gauge.
	drawBridge := func(x0, x1 float64) {
		span := x1 - x0
		// 1. Subtle continuous track line (always connects A ↔ Gauge ↔ B)
		drawLine(img, x0, avY, x1, avY, 2.0, color.NRGBA{255, 255, 255, 56})

		// 2. Gentle tapered harmonic wave thread merging flush into both anchor points
		const steps = 64
		prevX, prevY := x0, avY
		for i := 1; i <= steps; i++ {
			u := float64(i) / steps
			wx := x0 + span*u
			env := math.Sin(u * math.Pi)
			wy := avY - 11.0*env*math.Sin(u*math.Pi*3.0)
			alpha := uint8((45 + 95*rawPct) * env)
			drawLine(img, prevX, prevY, wx, wy, 1.5, color.NRGBA{224, 242, 254, alpha})
			prevX, prevY = wx, wy
		}

		// 3. Active luminous white connection beam reaching inward from each avatar based on pct
		if rawPct > 0 {
			tipX := x0 + span*rawPct
			drawLine(img, x0, avY, tipX, avY, 7.0, color.NRGBA{224, 242, 254, 52})
			drawLine(img, x0, avY, tipX, avY, 3.0, white)
			if p < 100 {
				drawCircleFilled(img, tipX, avY, 5.5, color.NRGBA{224, 242, 254, 95})
				drawCircleFilled(img, tipX, avY, 3.2, white)
			}
		}

		// 4. Clean flush anchor nodes snapped onto avatar rim and gauge outer arc
		drawCircleFilled(img, x0, avY, 4.5, color.NRGBA{2, 132, 199, 255})
		drawCircleFilled(img, x0, avY, 3.2, white)
		if p >= 100 {
			drawCircleFilled(img, x1, avY, 5.5, color.NRGBA{224, 242, 254, 115})
		}
		drawCircleFilled(img, x1, avY, 3.8, color.NRGBA{255, 255, 255, 195})
	}
	drawBridge(lStartX, lEndX)
	drawBridge(rStartX, rEndX)

	// Open-canvas profiles (no boxes — exact airy /rank identity aesthetic)
	drawAvatarCircle(img, leftAvX, avY, avR, p1.Avatar, initA, fHero)
	drawCenteredText(img, fTitle, int(leftAvX), 238, cleanA, white)

	drawAvatarCircle(img, rightAvX, avY, avR, p2.Avatar, initB, fHero)
	drawCenteredText(img, fTitle, int(rightAvX), 238, cleanB, white)

	// Center open-air /rank speedometer arc (no overlapping circles behind it)
	const startDeg, totalDeg = 155.0, 230.0
	arcPct := rawPct
	if arcPct < 0.05 {
		arcPct = 0.05
	}
	endDeg := startDeg + totalDeg*arcPct

	drawArc(img, cx, cy, outerArcR, 2.5, startDeg, startDeg+totalDeg, color.NRGBA{255, 255, 255, 95}, color.NRGBA{255, 255, 255, 95})
	drawArc(img, cx, cy, r, 30, startDeg, startDeg+totalDeg, color.NRGBA{255, 255, 255, 45}, color.NRGBA{255, 255, 255, 45})
	drawArc(img, cx, cy, r, 30, startDeg, endDeg, color.NRGBA{224, 242, 254, 150}, color.NRGBA{255, 255, 255, 245})

	// Clean white radial ticks inside the track arc (zero crowding against hero text)
	for i := 0; i <= 14; i++ {
		deg := (startDeg + totalDeg*float64(i)/14.0) * math.Pi / 180.0
		drawLine(img,
			cx+(r-13)*math.Cos(deg), cy+(r-13)*math.Sin(deg),
			cx+(r-3)*math.Cos(deg), cy+(r-3)*math.Sin(deg),
			2.0, color.NRGBA{255, 255, 255, 130})
	}
	if numSparkles := int(rawPct * 14); numSparkles >= 2 {
		for i := 0; i < numSparkles; i++ {
			deg := (startDeg + totalDeg*arcPct*(0.15+float64(i)/float64(numSparkles)*0.72)) * math.Pi / 180.0
			rad := r + float64((i*5)%13-6)
			drawCircleFilled(img, cx+rad*math.Cos(deg), cy+rad*math.Sin(deg), 2.0, color.NRGBA{255, 255, 255, 200})
		}
	}
	// Clean white needle
	nRad := endDeg * math.Pi / 180.0
	drawLine(img,
		cx+(r-16)*math.Cos(nRad), cy+(r-16)*math.Sin(nRad),
		cx+(r+16)*math.Cos(nRad), cy+(r+16)*math.Sin(nRad),
		4.0, white)

	// Delicate frosted heart centered cleanly inside top dome of gauge
	drawIconHeart(img, cx-10, cy-76, 20, color.NRGBA{224, 242, 254, 225})

	// Hero readout with wide clean margin inside the open gauge
	drawCenteredText(img, fHero, int(cx), int(cy)+2, fmt.Sprintf("%d%%", p), white)
	drawCenteredText(img, fMicro, int(cx), int(cy)+32, "COMPATIBILITY", ice)

	// Frosted verdict pill sitting cleanly below the open arc (20px+ clearance, zero overlap)
	phase := shipPhase(p)
	pillW := math.Max(184, float64(measureTextWidth(fChip, verdict))+48)
	drawRoundedGlassPanel(img, cx-pillW/2, 240, pillW, 38, 19,
		color.NRGBA{255, 255, 255, 45}, color.NRGBA{255, 255, 255, 26}, color.NRGBA{255, 255, 255, 85})
	drawCenteredText(img, fChip, int(cx), 265, verdict, white)

	// Bottom Milky Frosted Telemetry Strip (pixel-identical to /rank footer: y=318, h=78)
	drawRoundedGlassPanel(img, 0, 318, float64(W), 78, 0,
		color.NRGBA{255, 255, 255, 58}, color.NRGBA{255, 255, 255, 32}, color.NRGBA{255, 255, 255, 95})

	type footerStat struct {
		x     int
		title string
		sub   string
		draw  func(*image.RGBA, float64, float64, float64, color.NRGBA)
	}
	footerStats := []footerStat{
		{
			x:     44,
			title: phase,
			sub:   "Orbit alignment",
			draw:  drawIconHeart,
		},
		{
			x:     468,
			title: "Daily Reading",
			sub:   "Resets at 00:00 UTC",
			draw:  drawIconCompass,
		},
		{
			x:     868,
			title: "Powered by SEAL",
			sub:   "@sealchats",
			draw:  drawIconGlobe,
		},
	}

	for i, fs := range footerStats {
		if i > 0 {
			drawLine(img, float64(fs.x-28), 334, float64(fs.x-28), 382, 1.2, color.NRGBA{255, 255, 255, 48})
		}
		fs.draw(img, float64(fs.x), 334, 20, color.NRGBA{224, 242, 254, 245})
		drawText(img, fSub, fs.x+28, 352, fs.title, white)
		drawText(img, fSmall, fs.x+28, 376, fs.sub, iceDim)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func resolveShipTargets(b *gotgbot.Bot, ctx *ext.Context) (p1, p2 shipPerson, ok bool) {
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	p1 = shipPerson{ID: sender.Id, Name: playerDisplayName(sender)}

	var targets []shipPerson
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && !msg.ReplyToMessage.From.IsBot {
		targets = append(targets, shipPerson{ID: msg.ReplyToMessage.From.Id, Name: playerDisplayName(msg.ReplyToMessage.From)})
	}
	for _, ent := range msg.Entities {
		if ent.Type == "text_mention" && ent.User != nil && !ent.User.IsBot {
			targets = append(targets, shipPerson{ID: ent.User.Id, Name: playerDisplayName(ent.User)})
		} else if ent.Type == "mention" {
			raw := extractUTF16Slice(msg.Text, ent.Offset, ent.Length)
			if uid := extraction.GetUserId(b, raw); uid != 0 && uid != b.Id {
				name := raw
				if uname, n, found := user.GetUserInfoById(uid); found && n != "" {
					name = n
					if uname != "" {
						name = "@" + uname
					}
				}
				targets = append(targets, shipPerson{ID: uid, Name: name})
			}
		}
	}

	if len(targets) >= 2 {
		return targets[0], targets[1], true
	}
	if len(targets) == 1 {
		return p1, targets[0], true
	}

	// Pick a random active member from this group's crewboard if no target was specified.
	if isGroupChat(chat) {
		entries, _, err := crew.GetGroupCrewboard(tracing.UpdateContext(ctx), chat.Id, 20)
		if err == nil {
			var pool []shipPerson
			for _, e := range entries {
				if e.UserID != sender.Id {
					pool = append(pool, shipPerson{ID: e.UserID, Name: e.DisplayName})
				}
			}
			if len(pool) > 0 {
				defaultFun.mu.Lock()
				pick := pool[defaultFun.randIntN(len(pool))]
				defaultFun.mu.Unlock()
				return p1, pick, true
			}
		}
	}
	return p1, p2, false
}

func (moduleStruct) cmdShip(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat := ctx.EffectiveMessage, ctx.EffectiveChat
	p1, p2, ok := resolveShipTargets(b, ctx)
	if !ok {
		_, _ = msg.Reply(b, "💕 Tag someone or reply to their message with <code>/ship</code>!", nil)
		return ext.EndGroups
	}

	p1.Avatar = fetchUserAvatarBytes(b, p1.ID)
	p2.Avatar = fetchUserAvatarBytes(b, p2.ID)
	pct, coupleName, verdict := computeShipScoreAndVerdict(p1.ID, p2.ID, p1.Name, p2.Name)
	pngBytes, err := renderShipPNG(p1, p2, pct, coupleName, verdict)
	if err != nil {
		_, _ = msg.Reply(b, fmt.Sprintf("💕 <b>%s × %s</b> — <b>%d%%</b> (%s)", p1.Name, p2.Name, pct, verdict), nil)
		return ext.EndGroups
	}

	_, _ = b.SendPhoto(chat.Id, gotgbot.InputFileByReader("seal_ship.png", bytes.NewReader(pngBytes)), &gotgbot.SendPhotoOpts{
		ReplyParameters: &gotgbot.ReplyParameters{MessageId: msg.MessageId},
	})
	return ext.EndGroups
}
