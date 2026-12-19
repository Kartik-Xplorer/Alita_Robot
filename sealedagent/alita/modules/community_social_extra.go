package modules

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/callbackquery"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/config"
	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

var socialExtraModule = moduleStruct{
	moduleName:   "SocialExtra",
	handlerGroup: 27,
}

type confessState struct {
	enabled bool
	counter int
}

type confessDraft struct {
	chatID        int64
	groupTitle    string
	groupUsername string
	targetUser    string // optional "@username"
	isPublic      bool   // when targetUser != "", true = public blockquote, false = private button
	stage         string // "await_target", "await_visibility", or "await_msg"
}

type extraStore struct {
	mu           sync.Mutex
	activeRemind map[int64]int
	confess      map[int64]*confessState
	pendingConf  map[int64]*confessDraft // PM userID -> active confession draft
	botRef       *gotgbot.Bot
}

var defaultExtra = &extraStore{
	activeRemind: make(map[int64]int),
	confess:      make(map[int64]*confessState),
	pendingConf:  make(map[int64]*confessDraft),
}

// LoadSocialExtra registers /remind, /confess, /birthday, and the birthday job.
func LoadSocialExtra(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("remind", socialExtraModule.cmdRemind))
	dispatcher.AddHandler(handlers.NewCommand("confess", socialExtraModule.cmdConfess))
	dispatcher.AddHandler(handlers.NewCommand("clearconfess", socialExtraModule.cmdClearConfess))
	dispatcher.AddHandler(handlers.NewCommand("birthday", socialExtraModule.cmdBirthday))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("confess_cb"), socialExtraModule.cbConfess))
	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.Text, socialExtraModule.handleConfessPMInput), socialExtraModule.handlerGroup)
	log.Info("[Modules] SocialExtra module loaded")
}

// ---------- /remind ----------

func parseRemindDuration(raw string) (time.Duration, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, false
	}
	d, err := time.ParseDuration(s)
	if err == nil && d >= 5*time.Second && d <= 24*time.Hour {
		return d, true
	}
	// Support "2d" -> reject cleanly as max 24h
	return 0, false
}

func (moduleStruct) cmdRemind(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	args := ctx.Args()[1:]
	if len(args) < 2 {
		_, _ = msg.Reply(b, "⏰ <b>Usage:</b> <code>/remind 15m check SealWord</code>\n<i>Supports 5s to 24h (e.g., 30s, 15m, 2h).</i>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	dur, ok := parseRemindDuration(args[0])
	if !ok {
		_, _ = msg.Reply(b, "⏰ Invalid duration! Use between <b>5s</b> and <b>24h</b> (e.g., <code>30s</code>, <code>15m</code>, <code>2h</code>).", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	note := strings.TrimSpace(strings.Join(args[1:], " "))
	if len([]rune(note)) > 300 {
		note = string([]rune(note)[:300]) + "…"
	}

	defaultExtra.mu.Lock()
	if defaultExtra.activeRemind[user.Id] >= 3 {
		defaultExtra.mu.Unlock()
		_, _ = msg.Reply(b, "⏰ You already have <b>3 active reminders</b>! Wait for one to fire first.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	defaultExtra.activeRemind[user.Id]++
	defaultExtra.mu.Unlock()

	_, _ = msg.Reply(b, fmt.Sprintf("⏰ Anchored! I'll remind you in <b>%s</b>: <i>%s</i>", args[0], html.EscapeString(note)), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})

	chatID := chat.Id
	userID := user.Id
	name := playerDisplayName(user)
	time.AfterFunc(dur, func() {
		defaultExtra.mu.Lock()
		if defaultExtra.activeRemind[userID] > 0 {
			defaultExtra.activeRemind[userID]--
		}
		defaultExtra.mu.Unlock()
		_, _ = b.SendMessage(chatID, fmt.Sprintf(
			"⏰ <b>Reminder</b> for <a href=\"tg://user?id=%d\">%s</a>:\n\n%s",
			userID, html.EscapeString(name), html.EscapeString(note),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	})
	return ext.EndGroups
}

// ---------- /confess ----------

func getConfessEnabled(ctx context.Context, chatID int64) bool {
	if db.DB != nil {
		var row struct {
			Enabled bool `gorm:"column:enabled"`
		}
		if err := db.DB.WithContext(ctx).Raw(`SELECT enabled FROM confess_settings WHERE chat_id = ?`, chatID).Scan(&row).Error; err == nil {
			return row.Enabled
		}
	}
	defaultExtra.mu.Lock()
	defer defaultExtra.mu.Unlock()
	if s, ok := defaultExtra.confess[chatID]; ok {
		return s.enabled
	}
	return false
}

func setConfessEnabled(ctx context.Context, chatID int64, enabled bool) {
	if db.DB != nil {
		_ = db.DB.WithContext(ctx).Exec(`
			INSERT INTO confess_settings (chat_id, enabled, counter) VALUES (?, ?, 0)
			ON CONFLICT (chat_id) DO UPDATE SET enabled = EXCLUDED.enabled
		`, chatID, enabled).Error
	}
	defaultExtra.mu.Lock()
	s, ok := defaultExtra.confess[chatID]
	if !ok {
		s = &confessState{}
		defaultExtra.confess[chatID] = s
	}
	s.enabled = enabled
	defaultExtra.mu.Unlock()
}

func nextConfessNumber(ctx context.Context, chatID int64) int {
	if db.DB != nil {
		var num int
		if err := db.DB.WithContext(ctx).Raw(`
			INSERT INTO confess_settings (chat_id, enabled, counter) VALUES (?, TRUE, 1)
			ON CONFLICT (chat_id) DO UPDATE SET counter = confess_settings.counter + 1
			RETURNING counter
		`, chatID).Scan(&num).Error; err == nil && num > 0 {
			return num
		}
	}
	defaultExtra.mu.Lock()
	defer defaultExtra.mu.Unlock()
	s, ok := defaultExtra.confess[chatID]
	if !ok {
		s = &confessState{enabled: true}
		defaultExtra.confess[chatID] = s
	}
	s.counter++
	return s.counter
}

func (moduleStruct) cmdConfess(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	trCtx := tracing.UpdateContext(ctx)
	args := ctx.Args()[1:]

	if isGroupChat(chat) {
		if len(args) == 1 {
			low := strings.ToLower(args[0])
			if low == "on" || low == "off" {
				if !chat_status.IsUserAdmin(b, chat.Id, user.Id) {
					_, _ = msg.Reply(b, "🦭 Only group admins can toggle confessions!", nil)
					return ext.EndGroups
				}
				enabled := low == "on"
				setConfessEnabled(trCtx, chat.Id, enabled)
				if enabled {
					kb := gotgbot.InlineKeyboardMarkup{
						InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
							{{Text: "🤫 Send Anonymous Confession", Url: fmt.Sprintf("https://t.me/%s?start=confess_%d", b.Username, chat.Id)}},
						},
					}
					_, _ = msg.Reply(b, "🤫 <b>Anonymous Confessions enabled!</b>\nMembers can tap below to confess via PM (or type <code>/confess text</code> here and I'll delete your message).", &gotgbot.SendMessageOpts{
						ParseMode:   formatting.HTML,
						ReplyMarkup: kb,
					})
				} else {
					_, _ = msg.Reply(b, "⚓ Anonymous Confessions are now <b>off</b> in this group.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
				}
				return ext.EndGroups
			}
		}

		if !getConfessEnabled(trCtx, chat.Id) {
			_, _ = msg.Reply(b, "🤫 Confessions are currently off here. An admin can enable them with <code>/confess on</code>.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
			return ext.EndGroups
		}

		if len(args) == 0 {
			kb := gotgbot.InlineKeyboardMarkup{
				InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
					{{Text: "🤫 Confess Anonymously in PM", Url: fmt.Sprintf("https://t.me/%s?start=confess_%d", b.Username, chat.Id)}},
				},
			}
			_, _ = msg.Reply(b, "🤫 Tap the button below to submit an anonymous confession via PM!", &gotgbot.SendMessageOpts{ReplyMarkup: kb})
			return ext.EndGroups
		}

		text := strings.TrimSpace(strings.Join(args, " "))
		var targetUser string
		if strings.HasPrefix(text, "@") {
			if fields := strings.Fields(text); len(fields) >= 2 {
				targetUser = fields[0]
				text = strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
			}
		}
		_, _ = b.DeleteMessage(chat.Id, msg.MessageId, nil)
		num := nextConfessNumber(trCtx, chat.Id)
		if targetUser != "" {
			if len([]rune(text)) > 170 {
				text = string([]rune(text)[:169]) + "…"
			}
			targetID := extraction.GetUserId(b, targetUser)
			w := defaultSocialGames.saveAnonymousWhisper(user.Id, targetID, targetUser, targetUser, text)
			kb := gotgbot.InlineKeyboardMarkup{
				InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
					{{Text: "👁️ Read Confession", Style: "primary", CallbackData: encodeCallbackData("game_wh", map[string]string{"id": w.id})}},
				},
			}
			_, _ = b.SendMessage(chat.Id, fmt.Sprintf(
				"🤫 <b>Anonymous Confession #%d</b>\n🎯 <b>For:</b> %s\n\n<i>Only %s can open this confession.</i>",
				num, html.EscapeString(targetUser), html.EscapeString(targetUser),
			), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML, ReplyMarkup: kb})
			return ext.EndGroups
		}
		if len([]rune(text)) > 600 {
			text = string([]rune(text)[:600]) + "…"
		}
		_, _ = b.SendMessage(chat.Id, fmt.Sprintf(
			"🤫 <b>Confession #%d</b>\n\n<blockquote>%s</blockquote>",
			num, html.EscapeString(text),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	// Private chat: /confess <group_id> <text> OR uses saved deep-link target group
	var targetChatID int64
	var targetUser string
	var isPublic bool
	var groupLabel string
	var body string
	if len(args) >= 2 {
		if id, err := strconv.ParseInt(args[0], 10, 64); err == nil && id < 0 {
			targetChatID = id
			body = strings.TrimSpace(strings.Join(args[1:], " "))
		}
	}
	if targetChatID == 0 {
		defaultExtra.mu.Lock()
		if draft := defaultExtra.pendingConf[user.Id]; draft != nil {
			targetChatID = draft.chatID
			targetUser = draft.targetUser
			isPublic = draft.isPublic
			groupLabel = draft.groupTitle
		}
		defaultExtra.mu.Unlock()
		body = strings.TrimSpace(strings.Join(args, " "))
	}

	if targetChatID == 0 || body == "" {
		_, _ = msg.Reply(b, "🤫 Tap the confession button in a group first, or send:\n<code>/confess -1001234567890 your secret here</code>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	// Allow `/confess @username message` when a group is already selected
	if targetUser == "" && strings.HasPrefix(body, "@") {
		if fields := strings.Fields(body); len(fields) >= 2 {
			targetUser = fields[0]
			body = strings.TrimSpace(strings.TrimPrefix(body, fields[0]))
		}
	}
	return postAnonymousConfession(b, msg, user.Id, targetChatID, groupLabel, targetUser, isPublic, body, trCtx)
}

func (moduleStruct) cmdClearConfess(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if chat.Type != "private" {
		_, _ = msg.Reply(b, "🔒 Use <code>/clearconfess</code> in PM with me.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	if config.AppConfig == nil || user.Id != config.AppConfig.OwnerId {
		_, _ = msg.Reply(b, "🦭 Only the bot owner can clear confession data.", nil)
		return ext.EndGroups
	}

	defaultExtra.mu.Lock()
	draftsCleared := len(defaultExtra.pendingConf)
	statesCleared := len(defaultExtra.confess)
	defaultExtra.pendingConf = make(map[int64]*confessDraft)
	defaultExtra.confess = make(map[int64]*confessState)
	defaultExtra.mu.Unlock()

	privCleared := defaultSocialGames.clearAnonymousWhispers()
	dbCleared := int64(0)
	if db.DB != nil {
		res := db.DB.WithContext(tracing.UpdateContext(ctx)).Exec(`DELETE FROM confess_settings`)
		if res.Error == nil {
			dbCleared = res.RowsAffected
		}
	}

	_, _ = msg.Reply(b, fmt.Sprintf(
		"🧹 <b>Confession data cleared!</b>\n• Private confessions removed: <b>%d</b>\n• Active PM drafts cleared: <b>%d</b>\n• Group states/counters reset: <b>%d</b> (DB rows: <b>%d</b>)",
		privCleared, draftsCleared, statesCleared, dbCleared,
	), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func formatConfessGroupLabel(b *gotgbot.Bot, chatID int64) (title, username string) {
	title = fmt.Sprintf("Group %d", chatID)
	if b == nil {
		return title, ""
	}
	if ch, err := b.GetChat(chatID, nil); err == nil && ch != nil {
		if strings.TrimSpace(ch.Title) != "" {
			title = ch.Title
		}
		username = ch.Username
	}
	return title, username
}

func postAnonymousConfession(b *gotgbot.Bot, replyMsg *gotgbot.Message, userID, targetChatID int64, groupTitle, targetUser string, isPublic bool, body string, trCtx context.Context) error {
	if !getConfessEnabled(trCtx, targetChatID) {
		_, _ = replyMsg.Reply(b, "⚓ Confessions are not enabled in that group.", nil)
		return ext.EndGroups
	}
	num := nextConfessNumber(trCtx, targetChatID)

	var err error
	if targetUser != "" && !isPublic {
		// Private targeted confession: only the tagged recipient can open it via popup.
		if len([]rune(body)) > 170 {
			body = string([]rune(body)[:169]) + "…"
		}
		targetID := extraction.GetUserId(b, targetUser)
		w := defaultSocialGames.saveAnonymousWhisper(userID, targetID, targetUser, targetUser, body)
		kb := gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
				{{Text: "👁️ Read Confession", Style: "primary", CallbackData: encodeCallbackData("game_wh", map[string]string{"id": w.id})}},
			},
		}
		_, err = b.SendMessage(targetChatID, fmt.Sprintf(
			"🤫 <b>Anonymous Confession #%d</b>\n🎯 <b>For:</b> %s\n\n<i>Only %s can open this confession.</i>",
			num, html.EscapeString(targetUser), html.EscapeString(targetUser),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML, ReplyMarkup: kb})
	} else if targetUser != "" && isPublic {
		if len([]rune(body)) > 600 {
			body = string([]rune(body)[:600]) + "…"
		}
		_, err = b.SendMessage(targetChatID, fmt.Sprintf(
			"🤫 <b>Confession #%d</b>\n🎯 <b>For:</b> %s\n\n<blockquote>%s</blockquote>",
			num, html.EscapeString(targetUser), html.EscapeString(body),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	} else {
		if len([]rune(body)) > 600 {
			body = string([]rune(body)[:600]) + "…"
		}
		_, err = b.SendMessage(targetChatID, fmt.Sprintf(
			"🤫 <b>Confession #%d</b>\n\n<blockquote>%s</blockquote>",
			num, html.EscapeString(body),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}

	if err != nil {
		_, _ = replyMsg.Reply(b, "🦑 Could not deliver confession to that group. Make sure I'm still a member there.", nil)
		return ext.EndGroups
	}

	defaultExtra.mu.Lock()
	delete(defaultExtra.pendingConf, userID)
	defaultExtra.mu.Unlock()

	if groupTitle == "" {
		groupTitle, _ = formatConfessGroupLabel(b, targetChatID)
	}
	_, _ = replyMsg.Reply(b, fmt.Sprintf("✅ Posted anonymously as <b>Confession #%d</b> in <b>%s</b>!", num, html.EscapeString(groupTitle)), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func confessDeepLinkHandler(b *gotgbot.Bot, ctx *ext.Context, u *gotgbot.User, arg string) error {
	msg := ctx.EffectiveMessage
	rawID := strings.TrimPrefix(arg, "confess_")
	chatID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || chatID >= 0 {
		_, _ = msg.Reply(b, "Invalid confession link.", nil)
		return ext.EndGroups
	}
	trCtx := tracing.UpdateContext(ctx)
	if !getConfessEnabled(trCtx, chatID) {
		_, _ = msg.Reply(b, "⚓ Confessions are currently turned off in that group.", nil)
		return ext.EndGroups
	}

	title, uname := formatConfessGroupLabel(b, chatID)
	groupDisplay := html.EscapeString(title)
	if uname != "" {
		groupDisplay += fmt.Sprintf(" (@%s)", html.EscapeString(uname))
	}

	defaultExtra.mu.Lock()
	defaultExtra.pendingConf[u.Id] = &confessDraft{
		chatID:        chatID,
		groupTitle:    title,
		groupUsername: uname,
		stage:         "await_target",
	}
	defaultExtra.mu.Unlock()

	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "📢 General Confession (Everyone)", CallbackData: encodeCallbackData("confess_cb", map[string]string{"act": "all"})}},
			{{Text: "❌ Cancel", CallbackData: encodeCallbackData("confess_cb", map[string]string{"act": "cancel"})}},
		},
	}
	_, _ = msg.Reply(b, fmt.Sprintf(
		"🤫 <b>Anonymous Confession</b>\n📍 <b>Group:</b> %s\n\n<b>Who is this confession for?</b>\n• Reply with a <b>@username</b> (e.g. <code>@john</code>) to confess to someone specific\n• Or tap <b>General Confession</b> below\n• Or type your confession directly right here!",
		groupDisplay,
	), &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	return ext.EndGroups
}

func (moduleStruct) cbConfess(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "confess_cb")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	act, _ := decoded.Field("act")

	defaultExtra.mu.Lock()
	draft := defaultExtra.pendingConf[query.From.Id]
	if act == "cancel" {
		delete(defaultExtra.pendingConf, query.From.Id)
		defaultExtra.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Cancelled"})
		if query.Message != nil {
			_, _, _ = b.EditMessageText(&gotgbot.EditMessageTextOpts{
				ChatId:    query.Message.GetChat().Id,
				MessageId: query.Message.GetMessageId(),
				Text:      "❌ Confession cancelled.",
			})
		}
		return ext.EndGroups
	}
	if draft == nil {
		defaultExtra.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Tap the confess button in a group first!", ShowAlert: true})
		return ext.EndGroups
	}
	if act == "all" {
		draft.targetUser = ""
		draft.isPublic = true
		draft.stage = "await_msg"
	} else if act == "vis_private" {
		draft.isPublic = false
		draft.stage = "await_msg"
	} else if act == "vis_public" {
		draft.isPublic = true
		draft.stage = "await_msg"
	}
	title := draft.groupTitle
	targetUser := draft.targetUser
	isPublic := draft.isPublic
	defaultExtra.mu.Unlock()

	_, _ = query.Answer(b, nil)
	if query.Message != nil {
		kb := gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
				{{Text: "❌ Cancel", CallbackData: encodeCallbackData("confess_cb", map[string]string{"act": "cancel"})}},
			},
		}
		var prompt string
		if targetUser != "" {
			visLabel := "🔒 Private (only " + html.EscapeString(targetUser) + " can read, max 170 chars)"
			if isPublic {
				visLabel = "📢 Public (everyone in group can read)"
			}
			prompt = fmt.Sprintf(
				"🤫 <b>Anonymous Confession</b>\n📍 <b>Group:</b> %s\n🎯 <b>For:</b> %s\n👁️ <b>Visibility:</b> %s\n\n✍️ Type your confession message now:",
				html.EscapeString(title), html.EscapeString(targetUser), visLabel,
			)
		} else {
			prompt = fmt.Sprintf(
				"🤫 <b>Anonymous Confession</b>\n📍 <b>Group:</b> %s\n📢 <b>For:</b> Everyone (Public)\n\n✍️ Type your confession message now:",
				html.EscapeString(title),
			)
		}
		_, _, _ = b.EditMessageText(&gotgbot.EditMessageTextOpts{
			ChatId:      query.Message.GetChat().Id,
			MessageId:   query.Message.GetMessageId(),
			Text:        prompt,
			ParseMode:   formatting.HTML,
			ReplyMarkup: kb,
		})
	}
	return ext.EndGroups
}

func (moduleStruct) handleConfessPMInput(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	if ctx.EffectiveChat.Type != "private" {
		return ext.ContinueGroups
	}
	text := strings.TrimSpace(ctx.EffectiveMessage.Text)
	if text == "" || strings.HasPrefix(text, "/") {
		return ext.ContinueGroups
	}

	user := ctx.EffectiveUser
	defaultExtra.mu.Lock()
	draft := defaultExtra.pendingConf[user.Id]
	if draft == nil {
		defaultExtra.mu.Unlock()
		return ext.ContinueGroups
	}

	// Stage 1: user can either enter @username alone, `@username message`, or a general message directly.
	if draft.stage == "await_target" && strings.HasPrefix(text, "@") {
		fields := strings.Fields(text)
		if len(fields) == 1 && len([]rune(fields[0])) > 1 {
			draft.targetUser = fields[0]
			draft.isPublic = false
			draft.stage = "await_visibility"
			title := draft.groupTitle
			defaultExtra.mu.Unlock()

			kb := gotgbot.InlineKeyboardMarkup{
				InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
					{
						{Text: "🔒 Private (Only Them)", CallbackData: encodeCallbackData("confess_cb", map[string]string{"act": "vis_private"})},
						{Text: "📢 Public (Everyone)", CallbackData: encodeCallbackData("confess_cb", map[string]string{"act": "vis_public"})},
					},
					{{Text: "❌ Cancel", CallbackData: encodeCallbackData("confess_cb", map[string]string{"act": "cancel"})}},
				},
			}
			_, _ = ctx.EffectiveMessage.Reply(b, fmt.Sprintf(
				"🤫 <b>Anonymous Confession</b>\n📍 <b>Group:</b> %s\n🎯 <b>For:</b> %s\n\nChoose who can read this confession (or send your message now for <b>Private</b>):",
				html.EscapeString(title), html.EscapeString(fields[0]),
			), &gotgbot.SendMessageOpts{
				ParseMode:   formatting.HTML,
				ReplyMarkup: kb,
			})
			return ext.EndGroups
		}
		if len(fields) >= 2 {
			draft.targetUser = fields[0]
			text = strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
		}
	}

	targetChatID := draft.chatID
	groupTitle := draft.groupTitle
	targetUser := draft.targetUser
	isPublic := draft.isPublic
	defaultExtra.mu.Unlock()

	return postAnonymousConfession(b, ctx.EffectiveMessage, user.Id, targetChatID, groupTitle, targetUser, isPublic, text, tracing.UpdateContext(ctx))
}

// ---------- /birthday ----------

func parseBirthdayArg(raw string) (day, month int, ok bool) {
	parts := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool {
		return r == '-' || r == '/' || r == '.'
	})
	if len(parts) != 2 {
		return 0, 0, false
	}
	d, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, 0, false
	}
	return d, m, true
}

func (moduleStruct) cmdBirthday(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	defaultExtra.mu.Lock()
	defaultExtra.botRef = b
	defaultExtra.mu.Unlock()

	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🎂 Set your birthday inside a group chat so the crew can celebrate with you!", nil)
		return ext.EndGroups
	}
	trCtx := tracing.UpdateContext(ctx)
	args := ctx.Args()[1:]

	if len(args) > 0 && strings.ToLower(args[0]) == "off" {
		if db.DB != nil {
			_ = db.DB.WithContext(trCtx).Exec(`DELETE FROM user_birthdays WHERE user_id = ? AND chat_id = ?`, user.Id, chat.Id).Error
		}
		_, _ = msg.Reply(b, "⚓ Removed your birthday from this group's calendar.", nil)
		return ext.EndGroups
	}

	if len(args) == 0 {
		if db.DB != nil {
			var row struct {
				BirthDay   int `gorm:"column:birth_day"`
				BirthMonth int `gorm:"column:birth_month"`
			}
			if err := db.DB.WithContext(trCtx).Raw(`SELECT birth_day, birth_month FROM user_birthdays WHERE user_id = ? AND chat_id = ?`, user.Id, chat.Id).Scan(&row).Error; err == nil && row.BirthDay > 0 {
				_, _ = msg.Reply(b, fmt.Sprintf("🎂 Your saved birthday here is <b>%02d-%02d</b>. Use <code>/birthday off</code> to remove it.", row.BirthDay, row.BirthMonth), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
				return ext.EndGroups
			}
		}
		_, _ = msg.Reply(b, "🎂 Save your birthday with <code>/birthday DD-MM</code> (example: <code>/birthday 18-12</code>)!", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	day, month, ok := parseBirthdayArg(args[0])
	if !ok {
		_, _ = msg.Reply(b, "🎂 Please use <code>DD-MM</code> format (e.g., <code>/birthday 25-07</code>).", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	name := playerDisplayName(user)
	if db.DB != nil {
		_ = db.DB.WithContext(trCtx).Exec(`
			INSERT INTO user_birthdays (user_id, chat_id, display_name, birth_day, birth_month, last_celebrated_year)
			VALUES (?, ?, ?, ?, ?, 0)
			ON CONFLICT (user_id, chat_id) DO UPDATE SET
				display_name = EXCLUDED.display_name,
				birth_day = EXCLUDED.birth_day,
				birth_month = EXCLUDED.birth_month
		`, user.Id, chat.Id, name, day, month).Error
	}
	_, _ = msg.Reply(b, fmt.Sprintf("🎂 Saved! I'll celebrate your birthday on <b>%02d-%02d</b> with +50 Harbour Points!", day, month), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func runBirthdayCheck(ctx context.Context) error {
	defaultExtra.mu.Lock()
	b := defaultExtra.botRef
	defaultExtra.mu.Unlock()
	if b == nil || db.DB == nil {
		return nil
	}

	now := time.Now().UTC()
	year, month, day := now.Year(), int(now.Month()), now.Day()
	var rows []struct {
		UserID      int64  `gorm:"column:user_id"`
		ChatID      int64  `gorm:"column:chat_id"`
		DisplayName string `gorm:"column:display_name"`
	}
	if err := db.DB.WithContext(ctx).Raw(`
		SELECT user_id, chat_id, display_name
		FROM user_birthdays
		WHERE birth_day = ? AND birth_month = ? AND last_celebrated_year < ?
	`, day, month, year).Scan(&rows).Error; err != nil {
		return nil
	}

	for _, r := range rows {
		crew.RecordBonusPoints(r.ChatID, r.UserID, r.DisplayName, "", 50, false)
		_, _ = b.SendMessage(r.ChatID, fmt.Sprintf(
			"🎂🎉 <b>HAPPY BIRTHDAY, <a href=\"tg://user?id=%d\">%s</a>!</b>\n\nThe whole harbour raises a glass (+50 Harbour Points)!",
			r.UserID, html.EscapeString(r.DisplayName),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		_ = db.DB.WithContext(ctx).Exec(`
			UPDATE user_birthdays SET last_celebrated_year = ? WHERE user_id = ? AND chat_id = ?
		`, year, r.UserID, r.ChatID).Error
	}
	return nil
}

func init() {
	RegisterLegacyModule("SocialExtra", 295, LoadSocialExtra)
	RegisterDeepLinkHandler("confess_", confessDeepLinkHandler)
	jobs.Register("birthdayCheck", 1*time.Hour, runBirthdayCheck)
}
