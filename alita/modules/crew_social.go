package modules

import (
	"fmt"
	"html"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

var crewSocialModule = moduleStruct{
	moduleName:   "CrewSocial",
	handlerGroup: 25,
}

// LoadCrewSocial registers /daily, /toast (/kudos), and passive reply-kudos tracking.
func LoadCrewSocial(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("daily", crewSocialModule.cmdDaily))
	dispatcher.AddHandler(handlers.NewCommand("toast", crewSocialModule.cmdToast))
	dispatcher.AddHandler(handlers.NewCommand("kudos", crewSocialModule.cmdToast))
	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.Text, crewSocialModule.watchKudos), crewSocialModule.handlerGroup)
	log.Info("[Modules] CrewSocial module loaded")
}

func (moduleStruct) cmdDaily(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	trCtx := tracing.UpdateContext(ctx)

	res, err := crew.ClaimDaily(trCtx, chat.Id, sender.Id, playerDisplayName(sender), sender.Username)
	if err != nil {
		_, _ = msg.Reply(b, "🦑 Oh, tentacles! Could not claim your daily tide right now.", nil)
		return ext.EndGroups
	}
	if !res.Claimed {
		_, _ = msg.Reply(b, fmt.Sprintf(
			"⚓ You already claimed today's tide bonus! Current streak: <b>%d days</b> (Best: %d).\nCome back after 00:00 UTC!",
			res.NewStreak, res.BestStreak,
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	_, _ = msg.Reply(b, fmt.Sprintf(
		"🌊 <b>DAILY TIDE CLAIMED!</b>\n\n+%d Harbour Points · <b>%dd Streak</b> (Best: %dd)\nRank: <b>%s</b> (%s pts)",
		res.PointsAwarded, res.NewStreak, res.BestStreak,
		html.EscapeString(res.Rank.Title), formatCommaInt(res.TotalPoints),
	), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func (moduleStruct) cmdToast(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🫡 Send /toast inside a group by replying to someone!", nil)
		return ext.EndGroups
	}

	targetID := extraction.ExtractUser(b, ctx)
	if targetID == 0 {
		_, _ = msg.Reply(b, "🫡 Reply to a sailor's message or mention `@username` with /toast to send +10 Harbour Points!", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	if targetID == b.Id {
		_, _ = msg.Reply(b, "🦭 Aw, thanks! Save your kudos for your fellow sailors.", nil)
		return ext.EndGroups
	}

	targetName := fmt.Sprintf("User %d", targetID)
	targetUsername := ""
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.From.Id == targetID {
		if msg.ReplyToMessage.From.IsBot {
			_, _ = msg.Reply(b, "🤖 Bots don't collect kudos — toast a human sailor!", nil)
			return ext.EndGroups
		}
		targetName = playerDisplayName(msg.ReplyToMessage.From)
		targetUsername = msg.ReplyToMessage.From.Username
	} else if uname, name, ok := user.GetUserInfoById(targetID); ok {
		if name != "" {
			targetName = name
		}
		targetUsername = uname
	}

	ok, reason := crew.AwardKudos(chat.Id, sender.Id, targetID, targetName, targetUsername)
	if !ok {
		_, _ = msg.Reply(b, "⚓ "+reason, nil)
		return ext.EndGroups
	}
	_, _ = msg.Reply(b, fmt.Sprintf(
		"🫡 <b>%s</b> toasted <b>%s</b> (+1 Kudos · +10 Harbour Points)!",
		html.EscapeString(playerDisplayName(sender)), html.EscapeString(targetName),
	), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func isThankYouReply(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	switch t {
	case "thanks", "thanks!", "thank you", "thank you!", "thx", "ty", "tysm", "kudos", "🫡":
		return true
	default:
		return false
	}
}

func (moduleStruct) watchKudos(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if sender.IsBot || !isGroupChat(chat) || msg.ReplyToMessage == nil || msg.ReplyToMessage.From == nil {
		return ext.ContinueGroups
	}
	target := msg.ReplyToMessage.From
	if target.IsBot || target.Id == sender.Id || !isThankYouReply(msg.Text) {
		return ext.ContinueGroups
	}
	if ok, _ := crew.AwardKudos(chat.Id, sender.Id, target.Id, playerDisplayName(target), target.Username); ok {
		_, _ = msg.Reply(b, fmt.Sprintf(
			"🫡 <b>+1 Kudos</b> to <b>%s</b> (+10 pts)",
			html.EscapeString(playerDisplayName(target)),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}
	return ext.ContinueGroups
}

func init() {
	RegisterLegacyModule("CrewSocial", 275, LoadCrewSocial)
}
