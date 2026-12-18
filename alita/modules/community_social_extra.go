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
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

var socialExtraModule = moduleStruct{
	moduleName: "SocialExtra",
}

type confessState struct {
	enabled bool
	counter int
}

type extraStore struct {
	mu           sync.Mutex
	activeRemind map[int64]int
	confess      map[int64]*confessState
	pendingConf  map[int64]int64 // PM userID -> target group chatID
	botRef       *gotgbot.Bot
}

var defaultExtra = &extraStore{
	activeRemind: make(map[int64]int),
	confess:      make(map[int64]*confessState),
	pendingConf:  make(map[int64]int64),
}

// LoadSocialExtra registers /remind, /confess, /birthday, and the birthday job.
func LoadSocialExtra(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("remind", socialExtraModule.cmdRemind))
	dispatcher.AddHandler(handlers.NewCommand("confess", socialExtraModule.cmdConfess))
	dispatcher.AddHandler(handlers.NewCommand("birthday", socialExtraModule.cmdBirthday))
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
		if len([]rune(text)) > 600 {
			text = string([]rune(text)[:600]) + "…"
		}
		_, _ = b.DeleteMessage(chat.Id, msg.MessageId, nil)
		num := nextConfessNumber(trCtx, chat.Id)
		_, _ = b.SendMessage(chat.Id, fmt.Sprintf(
			"🤫 <b>Confession #%d</b>\n\n<blockquote>%s</blockquote>",
			num, html.EscapeString(text),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	// Private chat: /confess <group_id> <text> OR uses saved deep-link target group
	var targetChatID int64
	var body string
	if len(args) >= 2 {
		if id, err := strconv.ParseInt(args[0], 10, 64); err == nil && id < 0 {
			targetChatID = id
			body = strings.TrimSpace(strings.Join(args[1:], " "))
		}
	}
	if targetChatID == 0 {
		defaultExtra.mu.Lock()
		targetChatID = defaultExtra.pendingConf[user.Id]
		defaultExtra.mu.Unlock()
		body = strings.TrimSpace(strings.Join(args, " "))
	}

	if targetChatID == 0 || body == "" {
		_, _ = msg.Reply(b, "🤫 Tap the confession button in a group first, or send:\n<code>/confess -1001234567890 your secret here</code>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	if !getConfessEnabled(trCtx, targetChatID) {
		_, _ = msg.Reply(b, "⚓ Confessions are not enabled in that group.", nil)
		return ext.EndGroups
	}
	if len([]rune(body)) > 600 {
		body = string([]rune(body)[:600]) + "…"
	}
	num := nextConfessNumber(trCtx, targetChatID)
	if _, err := b.SendMessage(targetChatID, fmt.Sprintf(
		"🤫 <b>Confession #%d</b>\n\n<blockquote>%s</blockquote>",
		num, html.EscapeString(body),
	), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML}); err != nil {
		_, _ = msg.Reply(b, "🦑 Could not deliver confession to that group.", nil)
		return ext.EndGroups
	}
	_, _ = msg.Reply(b, fmt.Sprintf("✅ Posted anonymously as <b>Confession #%d</b>!", num), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func confessDeepLinkHandler(b *gotgbot.Bot, ctx *ext.Context, u *gotgbot.User, arg string) error {
	msg := ctx.EffectiveMessage
	chatID, err := strconv.ParseInt(arg, 10, 64)
	if err != nil || chatID >= 0 {
		_, _ = msg.Reply(b, "Invalid confession link.", nil)
		return ext.EndGroups
	}
	defaultExtra.mu.Lock()
	defaultExtra.pendingConf[u.Id] = chatID
	defaultExtra.mu.Unlock()
	_, _ = msg.Reply(b, "🤫 Ready! Send:\n<code>/confess your secret message</code>\nand I'll post it anonymously to the group.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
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
