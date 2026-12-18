package modules

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/db/warns"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

var crewModule = moduleStruct{
	moduleName:   "Crew",
	handlerGroup: 24,
}

type cachedAvatar struct {
	data      []byte
	expiresAt time.Time
}

var (
	avatarCacheMu sync.Mutex
	avatarCache   = make(map[int64]cachedAvatar)
)

// LoadCrew registers /rank, /passport, /lb, /crewboard, and passive message tracking across all groups.
func LoadCrew(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("rank", crewModule.cmdPassport))
	dispatcher.AddHandler(handlers.NewCommand("passport", crewModule.cmdPassport))
	dispatcher.AddHandler(handlers.NewCommand("lb", crewModule.cmdCrewboard))
	dispatcher.AddHandler(handlers.NewCommand("crewboard", crewModule.cmdCrewboard))
	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.All, crewModule.watchCrewActivity), crewModule.handlerGroup)
	log.Info("[Modules] Crew module loaded")
}

func (moduleStruct) watchCrewActivity(_ *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	chat, user := ctx.EffectiveChat, ctx.EffectiveUser
	if user.IsBot || !isGroupChat(chat) {
		return ext.ContinueGroups
	}

	displayName := user.FirstName
	if user.LastName != "" {
		displayName += " " + user.LastName
	}
	if displayName == "" {
		displayName = user.Username
	}
	crew.RecordMessage(chat.Id, user.Id, displayName, user.Username)
	return ext.ContinueGroups
}

func fetchUserAvatarBytes(b *gotgbot.Bot, userID int64) []byte {
	if b == nil || userID == 0 {
		return nil
	}
	now := time.Now()
	avatarCacheMu.Lock()
	if entry, ok := avatarCache[userID]; ok && now.Before(entry.expiresAt) {
		avatarCacheMu.Unlock()
		return entry.data
	}
	avatarCacheMu.Unlock()

	var fileID string
	if photos, err := b.GetUserProfilePhotos(userID, &gotgbot.GetUserProfilePhotosOpts{Limit: 1}); err == nil && photos != nil && len(photos.Photos) > 0 && len(photos.Photos[0]) > 0 {
		// Pick smallest photo >= 160px for fast rendering.
		sizes := photos.Photos[0]
		fileID = sizes[0].FileId
		if len(sizes) > 1 {
			fileID = sizes[1].FileId
		}
	} else if c, err := b.GetChat(userID, nil); err == nil && c != nil && c.Photo != nil {
		fileID = c.Photo.SmallFileId
	}
	if fileID == "" {
		return nil
	}

	tgFile, err := b.GetFile(fileID, nil)
	if err != nil || tgFile == nil || tgFile.FilePath == "" {
		log.Debugf("[Crew] GetFile failed for user %d: %v", userID, err)
		return nil
	}

	fileURL := b.FileURL(b.Token, tgFile.FilePath, nil)
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(fileURL)
	if err != nil {
		log.Debugf("[Crew] Avatar download failed for user %d: %v", userID, err)
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		log.Debugf("[Crew] Avatar HTTP status %d for user %d", resp.StatusCode, userID)
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil || len(data) == 0 {
		return nil
	}

	avatarCacheMu.Lock()
	if len(avatarCache) > 500 {
		avatarCache = make(map[int64]cachedAvatar)
	}
	avatarCache[userID] = cachedAvatar{data: data, expiresAt: now.Add(10 * time.Minute)}
	avatarCacheMu.Unlock()
	return data
}

func fetchAvatarsBatch(b *gotgbot.Bot, entries []crew.CrewboardEntry, limit int) map[int64][]byte {
	n := min(limit, len(entries))
	out := make(map[int64][]byte, n)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		uid := entries[i].UserID
		wg.Add(1)
		go func() {
			defer wg.Done()
			if data := fetchUserAvatarBytes(b, uid); len(data) > 0 {
				mu.Lock()
				out[uid] = data
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

func (moduleStruct) cmdPassport(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	trCtx := tracing.UpdateContext(ctx)

	targetID := extraction.ExtractUser(b, ctx)
	if targetID == 0 {
		targetID = sender.Id
	}

	targetName := sender.FirstName
	if sender.LastName != "" {
		targetName += " " + sender.LastName
	}
	targetUsername := sender.Username
	if targetID != sender.Id {
		if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.From.Id == targetID {
			targetName = msg.ReplyToMessage.From.FirstName
			if msg.ReplyToMessage.From.LastName != "" {
				targetName += " " + msg.ReplyToMessage.From.LastName
			}
			targetUsername = msg.ReplyToMessage.From.Username
		} else if uname, name, found := user.GetUserInfoById(targetID); found {
			if name != "" {
				targetName = name
			}
			targetUsername = uname
		} else {
			targetName = fmt.Sprintf("User %d", targetID)
			targetUsername = ""
		}
	}
	if targetName == "" {
		targetName = "Sailor"
	}

	statsData, err := crew.GetPassportData(trCtx, chat.Id, targetID, targetName, targetUsername)
	if err != nil {
		_, _ = msg.Reply(b, "🦑 Oh, tentacles! Could not load your Crew Passport right now.", nil)
		return ext.EndGroups
	}

	warnCount, maxWarns := 0, 3
	if isGroupChat(chat) {
		warnCount, _ = warns.GetWarnsContext(trCtx, targetID, chat.Id)
		if ws := warns.GetWarnSettingContext(trCtx, chat.Id); ws != nil && ws.WarnLimit > 0 {
			maxWarns = ws.WarnLimit
		}
	}

	groupTitle := chat.Title
	if groupTitle == "" {
		groupTitle = "Private Waters"
	}

	avatarBytes := fetchUserAvatarBytes(b, targetID)
	pngBytes, err := renderPassportPNG(passportRenderInput{
		Stats:       statsData,
		GroupTitle:  groupTitle,
		WarnCount:   warnCount,
		MaxWarns:    maxWarns,
		AvatarBytes: avatarBytes,
	})
	if err != nil {
		log.Errorf("[Crew] renderPassportPNG failed: %v", err)
		_, _ = msg.Reply(b, "🦑 Oh, tentacles! Could not render your Crew Passport image.", nil)
		return ext.EndGroups
	}

	_, err = b.SendPhoto(chat.Id, gotgbot.InputFileByReader("crew_passport.png", bytes.NewReader(pngBytes)), &gotgbot.SendPhotoOpts{
		ReplyParameters: &gotgbot.ReplyParameters{MessageId: msg.MessageId},
	})
	if err != nil {
		log.Debugf("[Crew] SendPhoto passport failed: %v", err)
	}
	return ext.EndGroups
}

func (moduleStruct) cmdCrewboard(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil {
		return ext.EndGroups
	}
	msg, chat := ctx.EffectiveMessage, ctx.EffectiveChat
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🌊 Crewboard shows the top sailors of a group. Run /lb inside a group!", nil)
		return ext.EndGroups
	}

	trCtx, cancel := context.WithTimeout(tracing.UpdateContext(ctx), 5*time.Second)
	defer cancel()

	entries, totalMembers, err := crew.GetGroupCrewboard(trCtx, chat.Id, 10)
	if err != nil {
		_, _ = msg.Reply(b, "🦑 Oh, tentacles! Could not load the Crewboard right now.", nil)
		return ext.EndGroups
	}

	groupTitle := chat.Title
	if groupTitle == "" {
		groupTitle = "This Harbour"
	}
	avatars := fetchAvatarsBatch(b, entries, 7)
	pngBytes, err := renderCrewboardPNG(groupTitle, entries, totalMembers, avatars)
	if err != nil {
		log.Errorf("[Crew] renderCrewboardPNG failed: %v", err)
		_, _ = msg.Reply(b, "🦑 Oh, tentacles! Could not render Crewboard.", nil)
		return ext.EndGroups
	}

	_, err = b.SendPhoto(chat.Id, gotgbot.InputFileByReader("crewboard.png", bytes.NewReader(pngBytes)), &gotgbot.SendPhotoOpts{
		ReplyParameters: &gotgbot.ReplyParameters{MessageId: msg.MessageId},
	})
	if err != nil {
		log.Debugf("[Crew] SendPhoto crewboard failed: %v", err)
	}
	return ext.EndGroups
}

func init() {
	RegisterLegacyModule("Crew", 290, LoadCrew)
}
