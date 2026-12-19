package modules

import (
	"fmt"
	"html"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
)

var sealMagicModule = moduleStruct{
	moduleName:   "SealMagic",
	handlerGroup: 21,
}

const (
	defaultSealUserCooldown  = 3 * time.Minute
	defaultSealGroupCooldown = 30 * time.Second
	defaultLegendaryChance   = 100 // 1 in 100 valid summons
	defaultRareEventChance   = 40  // 1 in 40 valid summons
)

var sealTitles = []string{
	"The Supreme Waddler",
	"Grand Wizard of the Tides",
	"Minister of Fish Affairs",
	"Lord of the Seventh Wave",
	"Certified Ocean Menace",
	"Keeper of the Forbidden Shell",
	"Admiral of Absolutely Nothing",
	"The Eight-Tentacled Witness",
	"Ocean's Unpaid Intern",
	"Professional Wave Disturber",
}

var sealSummonReplies = []string{
	// 01 · Ancient seal
	"<b>THE ANCIENT SEAL HAS AWAKENED.</b>\n\nThe ocean has been waiting 10,000 years for this moment.\n\nAnd you woke it up with one emoji?\n\n🦭 Congratulations. You are now officially part of the weirdest ocean in existence.\n\n<b>Psst... there are more secrets hidden here.</b>",
	// 02 · Wrong button
	"<b>🚨 OH NO. YOU PRESSED THE WRONG SEAL.</b>\n\nJust kidding.\n\nActually, the right one.\n\nA secret has been unlocked. The dolphins are discussing you right now.\n\n<b>There are more things to discover. Keep looking.</b>",
	// 03 · The chosen one
	"<b>👑 THE OCEAN HAS CHOSEN YOU.</b>\n\nYour royal title is:\n\n<i>Supreme Lord of the Waddling Fish.</i>\n\nYour duties include absolutely nothing.\n\n<b>This is only the beginning. SEAL has more surprises.</b>",
	// 04 · Kraken
	"<b>🐙 WAIT. SOMETHING JUST MOVED IN THE DEEP.</b>\n\nTHE KRAKEN HAS SEEN YOU.\n\nIt wants your Wi-Fi password.\n\nDo not trust it.\n\n<b>There are stranger things hidden in this group...</b>",
	// 05 · The fish meeting
	"<b>🐟 EMERGENCY FISH MEETING!</b>\n\nThe fish have gathered.\n\nTheir only question:\n\n\"Who sent the seal?\"\n\nThe meeting has been cancelled. Nobody knows why.\n\n<b>Keep exploring. The ocean is full of weird secrets.</b>",
	// 06 · Secret powers
	"<b>✨ YOU HAVE UNLOCKED A SECRET POWER!</b>\n\nYour new ability:\n\n• 200% more waterproof.\n• Ability to detect suspicious fish.\n• Ability to waddle with confidence.\n\nSide effects may include excessive seal behaviour.\n\n<b>There are more hidden surprises here.</b>",
	// 07 · The time traveller
	"<b>⏳ WHOA. YOU JUST WOKE UP A SEAL FROM THE FUTURE.</b>\n\nIt travelled 500 years to tell you one thing:\n\n\"Don't forget to drink water.\"\n\nThen it disappeared.\n\n<b>There are more mysteries waiting in SEAL.</b>",
	// 08 · The forbidden button
	"<b>⚠️ YOU HAVE ACTIVATED SOMETHING.</b>\n\nWe were told not to tell anyone about this.\n\nThe secret seal has noticed you.\n\nWe cannot say more.\n\n...actually, there are loads more secrets. Go find them.",
	// 09 · Underwater internet
	"<b>🌊 CONNECTING TO THE UNDERWATER INTERNET...</b>\n\nSignal found.\n\nFish online: 8,492.\n\nDolphins typing...\n\nA whale has entered the chat.\n\nConnection lost.\n\n<b>Try discovering another secret around here.</b>",
	// 10 · Seal army
	"<b>🦭 THE SEAL ARMY HAS BEEN NOTIFIED.</b>\n\n47 seals are now looking at you.\n\nOne is wearing sunglasses.\n\nAnother is holding a sandwich.\n\nNobody knows who is in charge.\n\n<b>This group has more surprises than you think.</b>",
	// 11 · Golden fish
	"<b>✨ YOU FOUND A GOLDEN FISH!</b>\n\nIt grants you one wish.\n\nChoose wisely.\n\nThe fish has already rejected your request for free pizza.\n\n<b>There are many more hidden surprises.</b>",
	// 12 · The secret password
	"<b>🔐 ACCESS GRANTED.</b>\n\nIdentity confirmed.\n\nSpecies: Human (probably).\n\nSeal level: 100%.\n\nWelcome to the secret side of SEAL.\n\n<b>This is not the only secret.</b>",
	// 13 · The dolphin gossip
	"<b>🐬 THE DOLPHINS ARE TALKING ABOUT YOU.</b>\n\nWe asked what they said.\n\nThey replied:\n\n\"Nice seal.\"\n\nThat's it. That's the entire report.\n\n<b>Keep searching. The ocean has more gossip.</b>",
	// 14 · The sea king
	"<b>👑 THE KING OF THE OCEAN HAS ARRIVED.</b>\n\nHe looked at your seal emoji.\n\nHe looked at us.\n\nHe said:\n\n\"Good taste.\"\n\nAnd went back to sleep.\n\n<b>There are more strange things waiting here.</b>",
	// 15 · The missing fish
	"<b>🚨 A FISH HAS GONE MISSING.</b>\n\nLast seen near your keyboard.\n\nSuspect: You.\n\nMotive: Unknown.\n\nReward: One imaginary sardine.\n\n<b>More secrets are hidden around SEAL.</b>",
	// 16 · Secret level
	"<b>🎮 SECRET LEVEL UNLOCKED!</b>\n\nWelcome to SEAL: Ocean Edition.\n\nCurrent level: 1.\n\nCurrent mission: Find another secret.\n\nDifficulty: Fishy.\n\n<b>You have only scratched the surface.</b>",
	// 17 · The magic shell
	"<b>🐚 THE MAGIC SHELL HAS SPOKEN.</b>\n\nIt says:\n\n\"You're cool.\"\n\nThen it went silent.\n\nThe shell is not very talkative.\n\n<b>But SEAL has plenty more to discover.</b>",
	// 18 · The great waddle
	"<b>🦭 STOP EVERYTHING.</b>\n\nTHE GREAT WADDLE HAS BEGUN.\n\nSomewhere, 500 seals are waddling in a circle.\n\nYou are invited.\n\nBring snacks.\n\n<b>And remember, this is just one of our secrets.</b>",
	// 19 · The secret agent
	"<b>🕵️ SEAL SECRET SERVICE REPORT</b>\n\nAgent: %s\n\nStatus: Suspiciously adorable.\n\nMission: Enjoy this group.\n\nWarning: More secrets may be discovered.\n\n<b>Your investigation starts now.</b>",
	// 20 · The final surprise
	"<b>YOU FOUND US.</b>\n\nYou sent one little seal.\n\nAnd now the whole ocean knows your name.\n\nWelcome to SEAL, where even the fish have secrets.\n\n🦭 <b>Don't stop exploring. You've only seen the beginning.</b>",
}

var sealClues = []string{
	"Try sending 🐚 next.",
	"The dolphins know something you don't.",
	"There are more secrets beneath the surface.",
	"Not everything in this ocean is what it seems.",
}

const legendaryGoldenSealReply = "✨ <b>LEGENDARY DISCOVERY!</b>\n\nTHE GOLDEN SEAL HAS FOUND YOU.\n\nThe ocean rarely chooses anyone.\n\n<b>TODAY, IT CHOSE YOU.</b>\n\nYou have discovered a secret that most members have never seen.\n\n🦭 <i>THE DEEP REMEMBERS.</i>"

var rareOceanEvents = []string{
	"🚨 <b>UNUSUAL ACTIVITY IN THE DEEP.</b>\n\nTHE KRAKEN IS ONLINE.\n\nLast seen stealing 14 fish and refusing to elaborate.",
	"🐬 <b>THE DOLPHIN COUNCIL HAS CONVENED.</b>\n\nThey have reviewed your recent activities.\n\nThe verdict: suspiciously fishy.",
	"🏴‍☠️ <b>TREASURE FOUND!</b>\n\nYou have discovered 3 imaginary goldfish and one extremely questionable seashell.",
}

var emojiTriggers = map[string]string{
	"🌊": "🌊 Wave received. Returning it with 300% more splash.",
	"🐙": "🐙 Eight arms detected. SealedAgent has temporarily become a multitasking machine.",
	"🐚": "🐚 You found the ancient shell. It says: buy more fish.",
	"🐟": "🐟 A wild fish has entered the conversation. It refuses to elaborate.",
	"🦈": "🦈 SHARK DETECTED. Everyone remain calm. Never mind. It's just Dave.",
}

type sealUserKey struct {
	chatID int64
	userID int64
}

type sealUserRecord struct {
	lastReplyIdx int
	lastSummonAt time.Time
	titles       []string
	rareCount    int
	summons      int
}

type sealMagicState struct {
	mu               sync.Mutex
	userCooldown     time.Duration
	groupCooldown    time.Duration
	legendaryChance  int
	rareEventChance  int
	nowFunc          func() time.Time
	randIntN         func(int) int
	users            map[sealUserKey]*sealUserRecord
	groupLastSummon  map[int64]time.Time
}

func newSealMagicState() *sealMagicState {
	return &sealMagicState{
		userCooldown:    defaultSealUserCooldown,
		groupCooldown:   defaultSealGroupCooldown,
		legendaryChance: defaultLegendaryChance,
		rareEventChance: defaultRareEventChance,
		nowFunc:         time.Now,
		randIntN:        rand.IntN,
		users:           make(map[sealUserKey]*sealUserRecord),
		groupLastSummon: make(map[int64]time.Time),
	}
}

var defaultSealMagic = newSealMagicState()

// LoadSealMagic registers the SEAL Magic Easter egg triggers and /secrets command.
func LoadSealMagic(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("secrets", sealMagicModule.secretsCmd))
	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.Text, sealMagicModule.handleMessage), sealMagicModule.handlerGroup)
	log.Info("[Modules] SealMagic module loaded")
}

func countStandaloneSeals(raw string) (int, bool) {
	cleaned := strings.ReplaceAll(raw, "\uFE0F", "")
	cleaned = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, cleaned)
	if cleaned == "" {
		return 0, false
	}
	count := 0
	for _, r := range cleaned {
		if r != '🦭' {
			return 0, false
		}
		count++
	}
	return count, count > 0
}

func (s *sealMagicState) canTrigger(chatID, userID int64) bool {
	now := s.nowFunc()
	key := sealUserKey{chatID: chatID, userID: userID}
	rec, seen := s.users[key]

	// Allow a user's first discovery in a group immediately unless the group was just triggered.
	if seen && s.userCooldown > 0 && now.Sub(rec.lastSummonAt) < s.userCooldown {
		return false
	}
	if lastGroup, ok := s.groupLastSummon[chatID]; ok && s.groupCooldown > 0 && now.Sub(lastGroup) < s.groupCooldown {
		return false
	}
	return true
}

func (s *sealMagicState) recordTriggerTime(chatID, userID int64) *sealUserRecord {
	now := s.nowFunc()
	key := sealUserKey{chatID: chatID, userID: userID}
	rec, ok := s.users[key]
	if !ok {
		rec = &sealUserRecord{lastReplyIdx: -1}
		s.users[key] = rec
	}
	rec.lastSummonAt = now
	s.groupLastSummon[chatID] = now
	return rec
}

func (s *sealMagicState) awardTitle(rec *sealUserRecord) string {
	var available []string
	for _, t := range sealTitles {
		if !slices.Contains(rec.titles, t) {
			available = append(available, t)
		}
	}
	if len(available) == 0 {
		return ""
	}
	picked := available[s.randIntN(len(available))]
	rec.titles = append(rec.titles, picked)
	return picked
}

func (s *sealMagicState) nextNormalReplyIdx(rec *sealUserRecord) int {
	n := len(sealSummonReplies)
	if n <= 1 {
		return 0
	}
	idx := s.randIntN(n)
	if idx == rec.lastReplyIdx {
		idx = (idx + 1 + s.randIntN(n-1)) % n
	}
	rec.lastReplyIdx = idx
	return idx
}

func (s *sealMagicState) buildSealSummonResponse(chatID, userID int64, displayName string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.canTrigger(chatID, userID) {
		return "", false
	}
	rec := s.recordTriggerTime(chatID, userID)
	rec.summons++

	if s.legendaryChance > 0 && s.randIntN(s.legendaryChance) == 0 {
		rec.rareCount++
		title := s.awardTitle(rec)
		crew.RecordSecretDiscovery(userID, len(rec.titles), rec.rareCount)
		if title != "" {
			return legendaryGoldenSealReply + fmt.Sprintf("\n\n👑 <b>Title unlocked:</b> <i>%s</i>", html.EscapeString(title)), true
		}
		return legendaryGoldenSealReply, true
	}

	if s.rareEventChance > 0 && s.randIntN(s.rareEventChance) == 0 {
		rec.rareCount++
		event := rareOceanEvents[s.randIntN(len(rareOceanEvents))]
		title := s.awardTitle(rec)
		crew.RecordSecretDiscovery(userID, len(rec.titles), rec.rareCount)
		if title != "" {
			return event + fmt.Sprintf("\n\n👑 <b>Title unlocked:</b> <i>%s</i>", html.EscapeString(title)), true
		}
		return event, true
	}

	idx := s.nextNormalReplyIdx(rec)
	reply := sealSummonReplies[idx]
	if idx == 18 {
		reply = fmt.Sprintf(reply, html.EscapeString(displayName))
	}

	if title := s.awardTitle(rec); title != "" && s.randIntN(2) == 0 {
		crew.RecordSecretDiscovery(userID, len(rec.titles), rec.rareCount)
		reply += fmt.Sprintf("\n\n👑 <b>Title unlocked:</b> <i>%s</i>", html.EscapeString(title))
	} else {
		crew.RecordSecretDiscovery(userID, len(rec.titles), rec.rareCount)
		if s.randIntN(4) == 0 {
			reply += "\n\n<i>" + sealClues[s.randIntN(len(sealClues))] + "</i>"
		}
	}

	return reply, true
}

func (s *sealMagicState) buildMultiSealResponse(chatID, userID int64, count int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.canTrigger(chatID, userID) {
		return "", false
	}
	rec := s.recordTriggerTime(chatID, userID)
	rec.summons++

	msg := fmt.Sprintf(
		"🦭 <b>THE WADDLE COUNCIL HAS ASSEMBLED!</b>\n\n%d seals arrived at once. The harbour floor is vibrating.\n\nMotion passed: more fish, fewer spammers.",
		count,
	)
	if title := s.awardTitle(rec); title != "" {
		msg += fmt.Sprintf("\n\n👑 <b>Title unlocked:</b> <i>%s</i>", html.EscapeString(title))
	}
	crew.RecordSecretDiscovery(userID, len(rec.titles), rec.rareCount)
	return msg, true
}

func (s *sealMagicState) buildEmojiResponse(chatID, userID int64, trimmed string) (string, bool) {
	reply, ok := emojiTriggers[trimmed]
	if !ok {
		return "", false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.canTrigger(chatID, userID) {
		return "", false
	}
	s.recordTriggerTime(chatID, userID)
	return reply, true
}

func (s *sealMagicState) getSecretsSummary(chatID, userID int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.users[sealUserKey{chatID: chatID, userID: userID}]
	if !ok {
		return "🧭 <b>YOUR SECRET COLLECTION</b>\n\nTitles discovered: 0\nRare discoveries: 0\n\nThe ocean still has secrets waiting for you. Try sending a standalone 🦭 in the chat!"
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "🧭 <b>YOUR SECRET COLLECTION</b>\n\nTitles discovered: %d\nRare discoveries: %d\n", len(rec.titles), rec.rareCount)
	if len(rec.titles) > 0 {
		sb.WriteString("\n<b>Unlocked titles:</b>\n")
		for _, t := range rec.titles {
			fmt.Fprintf(&sb, "• <i>%s</i>\n", html.EscapeString(t))
		}
	}
	sb.WriteString("\nThe ocean still has secrets waiting for you.")
	return sb.String()
}

func (moduleStruct) handleMessage(b *gotgbot.Bot, ctx *ext.Context) error {
	return defaultSealMagic.handleMessageWithBot(b, ctx)
}

func (s *sealMagicState) handleMessageWithBot(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveUser == nil || ctx.EffectiveChat == nil {
		return ext.ContinueGroups
	}
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser
	chat := ctx.EffectiveChat

	if user.IsBot || (b != nil && user.Id == b.Id) {
		return ext.ContinueGroups
	}

	trimmed := strings.TrimSpace(msg.Text)
	if trimmed == "" {
		return ext.ContinueGroups
	}

	var replyText string
	var matched bool

	if sealCount, isSeal := countStandaloneSeals(trimmed); isSeal {
		if sealCount == 1 {
			displayName := user.FirstName
			if user.Username != "" {
				displayName = "@" + user.Username
			}
			replyText, matched = s.buildSealSummonResponse(chat.Id, user.Id, displayName)
		} else {
			replyText, matched = s.buildMultiSealResponse(chat.Id, user.Id, sealCount)
		}
	} else {
		replyText, matched = s.buildEmojiResponse(chat.Id, user.Id, trimmed)
	}

	if !matched || replyText == "" {
		return ext.ContinueGroups
	}

	if _, err := msg.Reply(b, replyText, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML}); err != nil {
		log.Debugf("[SealMagic] Failed to send reply: %v", err)
	}
	return ext.ContinueGroups
}

func (moduleStruct) secretsCmd(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveUser == nil || ctx.EffectiveChat == nil {
		return ext.EndGroups
	}
	msg := ctx.EffectiveMessage
	summary := defaultSealMagic.getSecretsSummary(ctx.EffectiveChat.Id, ctx.EffectiveUser.Id)
	_, err := msg.Reply(b, summary, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	if err != nil {
		log.Debugf("[SealMagic] Failed to send /secrets reply: %v", err)
	}
	return ext.EndGroups
}

func init() {
	RegisterLegacyModule("SealMagic", 260, LoadSealMagic)
}
