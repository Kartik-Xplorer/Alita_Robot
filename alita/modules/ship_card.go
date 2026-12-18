package modules

import (
	"bytes"
	"fmt"
	"hash/fnv"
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

	r1 := []rune(sanitizeRenderText(fontBold, name1, "Sea"))
	r2 := []rune(sanitizeRenderText(fontBold, name2, "Mate"))
	half1 := len(r1) / 2
	if half1 < 2 && len(r1) >= 2 {
		half1 = 2
	} else if half1 == 0 {
		half1 = len(r1)
	}
	half2 := len(r2) / 2
	coupleName = string(r1[:half1]) + string(r2[half2:])
	if strings.TrimSpace(coupleName) == "" {
		coupleName = "SeaCrew"
	}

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
	return pct, coupleName, verdict
}

func renderShipPNG(p1, p2 shipPerson, pct int, coupleName, verdict string) ([]byte, error) {
	if err := ensureFonts(); err != nil {
		return nil, err
	}

	const W, H = 900, 480
	img := drawOceanCanvas(W, H,
		color.NRGBA{15, 23, 42, 255}, // #0f172a
		color.NRGBA{17, 24, 39, 255}, // #111827
		color.NRGBA{9, 13, 24, 255},  // #090d18
	)

	// Subtle orbital background arcs (matching dark card aesthetic)
	drawArc(img, 240, 210, 260, 1.4, 0, 360, color.NRGBA{255, 255, 255, 22}, color.NRGBA{255, 255, 255, 22})
	drawArc(img, 650, 260, 250, 1.4, 0, 360, color.NRGBA{255, 255, 255, 20}, color.NRGBA{255, 255, 255, 20})

	fTitle := newFace(fontBold, 26)
	fPct := newFace(fontBold, 34)
	fSub := newFace(fontSemiBold, 19)
	fSmall := newFace(fontRegular, 15)
	defer func() {
		for _, f := range []font.Face{fTitle, fPct, fSub, fSmall} {
			if f != nil {
				_ = f.Close()
			}
		}
	}()

	// Left vibrant cyan card (Person 1)
	drawRoundedGlassPanel(img, 76, 52, 348, 258, 44,
		color.NRGBA{14, 165, 233, 235}, color.NRGBA{2, 132, 199, 225}, color.NRGBA{125, 211, 252, 140})

	// Right offset vibrant violet-magenta card (Person 2)
	drawRoundedGlassPanel(img, 476, 98, 348, 258, 44,
		color.NRGBA{168, 85, 247, 235}, color.NRGBA{219, 39, 119, 230}, color.NRGBA{244, 114, 182, 140})

	clean1 := truncateRunes(sanitizeRenderText(fontBold, p1.Name, "Sailor 1"), 15)
	clean2 := truncateRunes(sanitizeRenderText(fontBold, p2.Name, "Sailor 2"), 15)
	l1, l2 := "S", "M"
	if r := []rune(clean1); len(r) > 0 {
		l1 = string(r[0])
	}
	if r := []rune(clean2); len(r) > 0 {
		l2 = string(r[0])
	}

	// Person 1 content
	drawCenteredText(img, fTitle, 250, 98, clean1, color.NRGBA{255, 255, 255, 255})
	drawAvatarCircle(img, 250, 200, 68, p1.Avatar, l1, fPct)

	// Person 2 content
	drawCenteredText(img, fTitle, 650, 144, clean2, color.NRGBA{255, 255, 255, 255})
	drawAvatarCircle(img, 650, 246, 68, p2.Avatar, l2, fPct)

	// Center glowing compatibility bridge badge
	drawCircleFilled(img, 450, 204, 54, color.NRGBA{15, 23, 42, 245})
	drawArc(img, 450, 204, 50, 4.5, -90, -90+360*math.Max(0.05, float64(pct)/100.0),
		color.NRGBA{56, 189, 248, 255}, color.NRGBA{236, 72, 153, 255})
	drawCenteredText(img, fPct, 450, 216, fmt.Sprintf("%d%%", pct), color.NRGBA{255, 255, 255, 255})

	// Bottom vibrant pill ("CoupleName · Verdict")
	pillText := fmt.Sprintf("%s · %s", truncateRunes(coupleName, 14), verdict)
	pillW := math.Max(340, float64(measureTextWidth(fSub, pillText))+72)
	pillX := (float64(W) - pillW) / 2.0
	drawRoundedGlassPanel(img, pillX, 392, pillW, 54, 27,
		color.NRGBA{236, 72, 153, 240}, color.NRGBA{147, 51, 234, 240}, color.NRGBA{255, 255, 255, 90})
	drawCenteredText(img, fSub, W/2, 426, pillText, color.NRGBA{255, 255, 255, 255})

	drawText(img, fSmall, 28, 34, "SEAL SHIP", color.NRGBA{148, 163, 184, 200})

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
