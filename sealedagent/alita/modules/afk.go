package modules

import (
	"fmt"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	dbuser "github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
)

var afkModule = moduleStruct{
	moduleName:   "AFK",
	handlerGroup: 27,
}

type afkEntry struct {
	userID   int64
	name     string
	username string
	reason   string
	since    time.Time
}

type afkStore struct {
	mu      sync.Mutex
	byID    map[int64]afkEntry
	byUname map[string]int64 // lowercase username without @ -> userID
	nowFunc func() time.Time
}

func newAFKStore() *afkStore {
	return &afkStore{
		byID:    make(map[int64]afkEntry),
		byUname: make(map[string]int64),
		nowFunc: time.Now,
	}
}

var defaultAFK = newAFKStore()

// LoadAFK registers /afk and the group presence/mention watcher.
func LoadAFK(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("afk", afkModule.cmdAFK))
	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.All, afkModule.watchAFK), afkModule.handlerGroup)
	log.Info("[Modules] AFK module loaded")
}

func (s *afkStore) set(userID int64, name, username, reason string) afkEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(reason) == "" {
		reason = "Away"
	}
	e := afkEntry{
		userID:   userID,
		name:     name,
		username: strings.TrimPrefix(strings.ToLower(username), "@"),
		reason:   reason,
		since:    s.nowFunc(),
	}
	s.byID[userID] = e
	if e.username != "" {
		s.byUname[e.username] = userID
	}
	return e
}

func (s *afkStore) clearIfSet(userID int64) (afkEntry, time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.byID[userID]
	if !ok {
		return afkEntry{}, 0, false
	}
	delete(s.byID, userID)
	if e.username != "" {
		delete(s.byUname, e.username)
	}
	return e, s.nowFunc().Sub(e.since), true
}

func (s *afkStore) getByID(userID int64) (afkEntry, time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.byID[userID]
	if !ok {
		return afkEntry{}, 0, false
	}
	return e, s.nowFunc().Sub(e.since), true
}

func (s *afkStore) getByUsername(uname string) (afkEntry, time.Duration, bool) {
	low := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(uname)), "@")
	if low == "" {
		return afkEntry{}, 0, false
	}
	s.mu.Lock()
	uid, ok := s.byUname[low]
	s.mu.Unlock()
	if !ok {
		uid = dbuser.GetUserIdByUserName(low)
	}
	if uid == 0 {
		return afkEntry{}, 0, false
	}
	return s.getByID(uid)
}

func formatAFKDuration(d time.Duration) string {
	if d < time.Minute {
		sec := max(1, int(d.Seconds()))
		return fmt.Sprintf("%ds", sec)
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	hrs := int(d.Hours())
	mins := int(d.Minutes()) % 60
	if hrs >= 24 {
		days := hrs / 24
		remH := hrs % 24
		if remH == 0 {
			return fmt.Sprintf("%dd", days)
		}
		return fmt.Sprintf("%dd %dh", days, remH)
	}
	if mins == 0 {
		return fmt.Sprintf("%dh", hrs)
	}
	return fmt.Sprintf("%dh %dm", hrs, mins)
}

func (moduleStruct) cmdAFK(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, u := ctx.EffectiveMessage, ctx.EffectiveUser
	reason := strings.TrimSpace(strings.Join(ctx.Args()[1:], " "))
	if len([]rune(reason)) > 140 {
		reason = string([]rune(reason)[:140])
	}
	e := defaultAFK.set(u.Id, playerDisplayName(u), u.Username, reason)
	_, _ = msg.Reply(b, fmt.Sprintf(
		"🦭 <b>%s</b> is now AFK: <i>%s</i>",
		html.EscapeString(e.name), html.EscapeString(e.reason),
	), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func extractUTF16Slice(text string, offset, length int64) string {
	if offset < 0 || length <= 0 {
		return ""
	}
	u16 := make([]uint16, 0, len(text))
	for _, r := range text {
		if r <= 0xFFFF {
			u16 = append(u16, uint16(r))
		} else {
			r -= 0x10000
			u16 = append(u16, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		}
	}
	start := int(offset)
	end := int(offset + length)
	if start >= len(u16) || end > len(u16) {
		return ""
	}
	var out strings.Builder
	for i := start; i < end; i++ {
		c := u16[i]
		if c >= 0xD800 && c <= 0xDBFF && i+1 < end {
			c2 := u16[i+1]
			if c2 >= 0xDC00 && c2 <= 0xDFFF {
				out.WriteRune(rune(0x10000 + (int(c-0xD800)<<10) + int(c2-0xDC00)))
				i++
				continue
			}
		}
		out.WriteRune(rune(c))
	}
	return out.String()
}

func (moduleStruct) watchAFK(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if sender.IsBot || !isGroupChat(chat) {
		return ext.ContinueGroups
	}

	// Don't immediately clear AFK on the /afk command itself.
	trimmed := strings.TrimSpace(msg.Text)
	if strings.HasPrefix(strings.ToLower(trimmed), "/afk") {
		return ext.ContinueGroups
	}

	if e, dur, wasAFK := defaultAFK.clearIfSet(sender.Id); wasAFK {
		_, _ = msg.Reply(b, fmt.Sprintf(
			"🌊 Welcome back, <b>%s</b>! You were away for <b>%s</b>.",
			html.EscapeString(e.name), formatAFKDuration(dur),
		), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}

	// Notify if replying to or mentioning an AFK user.
	notified := make(map[int64]bool)
	var notices []string
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.From.Id != sender.Id {
		if e, dur, ok := defaultAFK.getByID(msg.ReplyToMessage.From.Id); ok {
			notified[e.userID] = true
			notices = append(notices, fmt.Sprintf("🦭 <b>%s</b> is AFK: <i>%s</i> (%s ago)", html.EscapeString(e.name), html.EscapeString(e.reason), formatAFKDuration(dur)))
		}
	}

	srcText := msg.Text
	entities := msg.Entities
	if srcText == "" {
		srcText = msg.Caption
		entities = msg.CaptionEntities
	}
	for _, ent := range entities {
		switch ent.Type {
		case "text_mention":
			if ent.User != nil && ent.User.Id != sender.Id && !notified[ent.User.Id] {
				if e, dur, ok := defaultAFK.getByID(ent.User.Id); ok {
					notified[e.userID] = true
					notices = append(notices, fmt.Sprintf("🦭 <b>%s</b> is AFK: <i>%s</i> (%s ago)", html.EscapeString(e.name), html.EscapeString(e.reason), formatAFKDuration(dur)))
				}
			}
		case "mention":
			raw := extractUTF16Slice(srcText, ent.Offset, ent.Length)
			if e, dur, ok := defaultAFK.getByUsername(raw); ok && e.userID != sender.Id && !notified[e.userID] {
				notified[e.userID] = true
				notices = append(notices, fmt.Sprintf("🦭 <b>%s</b> is AFK: <i>%s</i> (%s ago)", html.EscapeString(e.name), html.EscapeString(e.reason), formatAFKDuration(dur)))
			}
		}
	}

	if len(notices) > 0 {
		_, _ = msg.Reply(b, strings.Join(notices, "\n"), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}
	return ext.ContinueGroups
}

func init() {
	RegisterLegacyModule("AFK", 270, LoadAFK)
}
