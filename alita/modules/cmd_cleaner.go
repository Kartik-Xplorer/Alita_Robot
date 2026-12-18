package modules

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db/cleancmd"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

var cleanCmdModule = moduleStruct{
	moduleName:   "CleanCmd",
	handlerGroup: 22,
}

type cleanCmdEntry struct {
	enabled  bool
	delaySec int
}

type cleanCmdState struct {
	mu    sync.RWMutex
	cache map[int64]cleanCmdEntry
}

func newCleanCmdState() *cleanCmdState {
	return &cleanCmdState{
		cache: make(map[int64]cleanCmdEntry),
	}
}

var defaultCleanCmd = newCleanCmdState()

func (s *cleanCmdState) get(ctx context.Context, chatID int64) cleanCmdEntry {
	s.mu.RLock()
	entry, ok := s.cache[chatID]
	s.mu.RUnlock()
	if ok {
		return entry
	}

	row, err := cleancmd.GetContext(ctx, chatID)
	if err != nil {
		log.Debugf("[CleanCmd] DB lookup failed for chat %d: %v", chatID, err)
		return cleanCmdEntry{delaySec: cleancmd.DefaultDelaySec}
	}
	entry = cleanCmdEntry{enabled: row.Enabled, delaySec: row.DelaySec}
	if entry.delaySec < 0 {
		entry.delaySec = cleancmd.DefaultDelaySec
	}

	s.mu.Lock()
	s.cache[chatID] = entry
	s.mu.Unlock()
	return entry
}

func (s *cleanCmdState) set(chatID int64, enabled bool, delaySec int) error {
	if delaySec < 0 {
		delaySec = 0
	}
	if err := cleancmd.Set(chatID, enabled, delaySec); err != nil {
		return err
	}
	s.mu.Lock()
	s.cache[chatID] = cleanCmdEntry{enabled: enabled, delaySec: delaySec}
	s.mu.Unlock()
	return nil
}

// LoadCleanCmd registers /cleancmd and the automatic command-cleanup watcher.
func LoadCleanCmd(dispatcher *ext.Dispatcher) {
	helpers.WrapCommand(dispatcher, helpers.CommandDescriptor{
		Name:       "cleancmd",
		PMGroupArg: helpers.PMGroupArgNone,
		RequiredChecks: []helpers.Check{
			helpers.RequireConnectedAdmin(helpers.BotAdminNotRequired),
			helpers.CanUserDelete(),
		},
	}, pipelineHandler(cleanCmdModule.cleanCmdConfig))

	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.Text, cleanCmdModule.watchCommands), cleanCmdModule.handlerGroup)
	log.Info("[Modules] CleanCmd module loaded")
}

func (moduleStruct) cleanCmdConfig(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	chat := ctx.EffectiveChat
	args := ctx.Args()[1:]

	cur := defaultCleanCmd.get(tracing.UpdateContext(ctx), chat.Id)
	if len(args) == 0 {
		status := "disabled"
		if cur.enabled {
			status = "enabled"
		}
		reply := fmt.Sprintf(
			"🧹 <b>Command Cleaner</b>\n\nStatus: <b>%s</b>\nDelete delay: <b>%ds</b>\n\nUsage:\n• <code>/cleancmd on</code> / <code>off</code>\n• <code>/cleancmd delay &lt;0-30&gt;</code>",
			status, cur.delaySec,
		)
		_, _ = msg.Reply(b, reply, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	sub := strings.ToLower(args[0])
	switch sub {
	case "on", "yes", "enable":
		if err := defaultCleanCmd.set(chat.Id, true, cur.delaySec); err != nil {
			_, _ = msg.Reply(b, "🦑 Oh, tentacles! Failed to save command cleaner setting.", nil)
			return ext.EndGroups
		}
		_, _ = msg.Reply(b, fmt.Sprintf("🧹 <b>Harbour sweep active!</b> User <code>/command</code> messages will be cleaned up after <b>%ds</b>.\n<i>Make sure I have permission to delete messages.</i>", cur.delaySec), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	case "off", "no", "disable":
		if err := defaultCleanCmd.set(chat.Id, false, cur.delaySec); err != nil {
			_, _ = msg.Reply(b, "🦑 Oh, tentacles! Failed to save command cleaner setting.", nil)
			return ext.EndGroups
		}
		_, _ = msg.Reply(b, "⚓ Command cleaner is now <b>off</b>. Commands will stay in the chat.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	case "delay":
		if len(args) < 2 {
			_, _ = msg.Reply(b, "Usage: <code>/cleancmd delay &lt;0-30&gt;</code>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
			return ext.EndGroups
		}
		sec, err := strconv.Atoi(args[1])
		if err != nil || sec < 0 || sec > 30 {
			_, _ = msg.Reply(b, "Please provide a delay between <b>0</b> and <b>30</b> seconds.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
			return ext.EndGroups
		}
		if err := defaultCleanCmd.set(chat.Id, cur.enabled, sec); err != nil {
			_, _ = msg.Reply(b, "🦑 Oh, tentacles! Failed to save delay.", nil)
			return ext.EndGroups
		}
		_, _ = msg.Reply(b, fmt.Sprintf("⚓ Anchored! Command clean delay set to <b>%ds</b>.", sec), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	default:
		_, _ = msg.Reply(b, "Usage: <code>/cleancmd on</code>, <code>/cleancmd off</code>, or <code>/cleancmd delay &lt;0-30&gt;</code>.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}
	return ext.EndGroups
}

func isGroupCommandMessage(msg *gotgbot.Message, chat *gotgbot.Chat) bool {
	if msg == nil || chat == nil {
		return false
	}
	if chat.Type != "group" && chat.Type != "supergroup" {
		return false
	}
	trimmed := strings.TrimSpace(msg.Text)
	return strings.HasPrefix(trimmed, "/") && len(trimmed) > 1
}

func (moduleStruct) watchCommands(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	msg := ctx.EffectiveMessage
	chat := ctx.EffectiveChat
	if ctx.EffectiveUser.IsBot || !isGroupCommandMessage(msg, chat) {
		return ext.ContinueGroups
	}

	entry := defaultCleanCmd.get(tracing.UpdateContext(ctx), chat.Id)
	if !entry.enabled {
		return ext.ContinueGroups
	}

	delay := time.Duration(entry.delaySec) * time.Second
	chatID := chat.Id
	msgID := msg.MessageId
	time.AfterFunc(delay, func() {
		if b == nil {
			return
		}
		if _, err := b.DeleteMessage(chatID, msgID, nil); err != nil {
			log.Debugf("[CleanCmd] Could not delete command message %d in chat %d: %v", msgID, chatID, err)
		}
	})

	return ext.ContinueGroups
}

func init() {
	RegisterLegacyModule("CleanCmd", 270, LoadCleanCmd)
}
