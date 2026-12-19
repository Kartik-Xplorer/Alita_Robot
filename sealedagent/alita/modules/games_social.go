package modules

import (
	"fmt"
	"html"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/callbackquery"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/inlinequery"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
)

var gamesSocialModule = moduleStruct{
	moduleName:   "GamesSocial",
	handlerGroup: 26,
}

// --- Sea Duel ---

type duelGame struct {
	id          string
	chatID      int64
	messageID   int64
	p1          gamePlayer
	p2          gamePlayer // id == 0 means open challenge anyone can accept
	stake       int64
	p1HP        int
	p2HP        int
	round       int
	p1Move      string
	p2Move      string
	p1LastMove  string
	p2LastMove  string
	lastSummary string
	expiryTmr   *time.Timer
}

type heistGame struct {
	chatID    int64
	hostID    int64
	messageID int64
	players   []gamePlayer
	tmr       *time.Timer
}

// --- Word Chain ---

type wordChainGame struct {
	chatID    int64
	hostID    int64
	lastWord  string
	lastUser  int64
	count     int
	usedWords map[string]bool
	idleTmr   *time.Timer
}

// --- Deep Sea Spy ---

type spyPhase int

const (
	spyLobby spyPhase = iota
	spyVoting
)

type spyGame struct {
	chatID    int64
	hostID    int64
	messageID int64
	phase     spyPhase
	players   []gamePlayer
	spyID     int64
	theme     string
	word      string
	votes     map[int64]int64 // voterID -> suspectID
	lobbyTmr  *time.Timer
	idleTmr   *time.Timer
}

type spyPrompt struct {
	theme string
	word  string
}

var spyPrompts = []spyPrompt{
	// Ocean & Places
	{theme: "Ocean & Harbour", word: "Submarine"},
	{theme: "Ocean & Harbour", word: "Coral Reef"},
	{theme: "Ocean & Harbour", word: "Lighthouse"},
	{theme: "Ocean & Harbour", word: "Cruise Ship"},
	{theme: "Ocean & Harbour", word: "Aquarium"},
	{theme: "Ocean & Harbour", word: "Sunken Temple"},
	// Food & Drinks
	{theme: "Food & Drinks", word: "Sushi"},
	{theme: "Food & Drinks", word: "Pizza"},
	{theme: "Food & Drinks", word: "Espresso"},
	{theme: "Food & Drinks", word: "Ice Cream"},
	{theme: "Food & Drinks", word: "Ramen"},
	{theme: "Food & Drinks", word: "Taco"},
	// Animals
	{theme: "Animals", word: "Dolphin"},
	{theme: "Animals", word: "Octopus"},
	{theme: "Animals", word: "Penguin"},
	{theme: "Animals", word: "Chameleon"},
	{theme: "Animals", word: "Flamingo"},
	{theme: "Animals", word: "Panda"},
	// Professions
	{theme: "Professions", word: "Astronaut"},
	{theme: "Professions", word: "Chef"},
	{theme: "Professions", word: "Detective"},
	{theme: "Professions", word: "Firefighter"},
	{theme: "Professions", word: "Pilot"},
	{theme: "Professions", word: "Surgeon"},
	// Everyday Places
	{theme: "Places", word: "Airport"},
	{theme: "Places", word: "Cinema"},
	{theme: "Places", word: "Library"},
	{theme: "Places", word: "Hospital"},
	{theme: "Places", word: "Coffee Shop"},
	{theme: "Places", word: "Gym"},
	// Tech & Objects
	{theme: "Tech & Gadgets", word: "Headphones"},
	{theme: "Tech & Gadgets", word: "Keyboard"},
	{theme: "Tech & Gadgets", word: "Satellite"},
	{theme: "Tech & Gadgets", word: "Drone"},
	{theme: "Tech & Gadgets", word: "Smartphone"},
	{theme: "Tech & Gadgets", word: "Camera"},
	// Sports & Games
	{theme: "Sports & Games", word: "Chess"},
	{theme: "Sports & Games", word: "Surfing"},
	{theme: "Sports & Games", word: "Basketball"},
	{theme: "Sports & Games", word: "Tennis"},
	{theme: "Sports & Games", word: "Archery"},
	{theme: "Sports & Games", word: "Bowling"},
}

type whisperEntry struct {
	id          string
	fromID      int64
	fromName    string
	toID        int64
	toUsername  string // lowercased without @ for inline @username whispers
	toName      string
	text        string
	isAnonymous bool
	createdAt   time.Time
}

type socialGamesManager struct {
	mu       sync.Mutex
	duels    map[string]*duelGame // key: duel ID
	chains   map[int64]*wordChainGame
	spies    map[int64]*spyGame
	heists   map[int64]*heistGame
	whispers map[string]*whisperEntry
	randIntN func(int) int
}

func newSocialGamesManager() *socialGamesManager {
	return &socialGamesManager{
		duels:    make(map[string]*duelGame),
		chains:   make(map[int64]*wordChainGame),
		spies:    make(map[int64]*spyGame),
		heists:   make(map[int64]*heistGame),
		whispers: make(map[string]*whisperEntry),
		randIntN: rand.IntN,
	}
}

var defaultSocialGames = newSocialGamesManager()

// LoadGamesSocial registers /duel, /chain, /spy, /heist, /whisper, and their callbacks/watchers.
func LoadGamesSocial(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("duel", gamesSocialModule.cmdDuel))
	dispatcher.AddHandler(handlers.NewCommand("chain", gamesSocialModule.cmdChain))
	dispatcher.AddHandler(handlers.NewCommand("spy", gamesSocialModule.cmdSpy))
	dispatcher.AddHandler(handlers.NewCommand("heist", gamesSocialModule.cmdHeist))
	dispatcher.AddHandler(handlers.NewCommand("whisper", gamesSocialModule.cmdWhisper))

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_duel"), gamesSocialModule.cbDuel))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_spy"), gamesSocialModule.cbSpy))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_heist"), gamesSocialModule.cbHeist))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_wh"), gamesSocialModule.cbWhisper))
	dispatcher.AddHandler(handlers.NewInlineQuery(inlinequery.All, gamesSocialModule.inlineWhisper))

	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.Text, gamesSocialModule.handleSocialInput), gamesSocialModule.handlerGroup)
	log.Info("[Modules] GamesSocial module loaded")
}

// ---------- /duel ----------

func duelMoveLabel(move string) string {
	switch move {
	case "cannon":
		return "💣 Cannon"
	case "shield":
		return "🛡️ Shield"
	case "net":
		return "🕸️ Net"
	case "trident":
		return "🔱 Trident"
	case "wave":
		return "🌊 Wave"
	default:
		return move
	}
}

func resolveDuelWinner(m1, m2 string) int {
	if m1 == m2 {
		return 0
	}
	// 5-way symmetric Ocean RPS: each move beats 2 and loses to 2.
	// Cannon > Net, Trident | Shield > Cannon, Wave | Net > Shield, Wave
	// Trident > Shield, Net | Wave > Cannon, Trident
	switch m1 {
	case "cannon":
		if m2 == "net" || m2 == "trident" {
			return 1
		}
	case "shield":
		if m2 == "cannon" || m2 == "wave" {
			return 1
		}
	case "net":
		if m2 == "shield" || m2 == "wave" {
			return 1
		}
	case "trident":
		if m2 == "shield" || m2 == "net" {
			return 1
		}
	case "wave":
		if m2 == "cannon" || m2 == "trident" {
			return 1
		}
	}
	return 2
}

func formatDuelHearts(hp int) string {
	if hp < 0 {
		hp = 0
	}
	if hp > 3 {
		hp = 3
	}
	return strings.Repeat("❤️", hp) + strings.Repeat("🖤", 3-hp)
}

func renderDuelText(d *duelGame) string {
	opp := "<i>Anyone in the harbour</i>"
	if d.p2.id != 0 {
		opp = fmt.Sprintf("<b>%s</b>", html.EscapeString(d.p2.name))
	}
	p1Status := "⏳"
	if d.p1Move != "" {
		p1Status = "✅"
	}
	p2Status := "⏳"
	if d.p2Move != "" {
		p2Status = "✅"
	}
	summary := ""
	if d.lastSummary != "" {
		summary = "\n\n" + d.lastSummary
	}
	return fmt.Sprintf(
		"⚔️ <b>SEA DUEL — Round %d</b> · <i>%d pts</i>\n\n"+
			"%s <b>%s</b> %s\n"+
			"%s %s %s%s\n\n"+
			"<i>5 moves · 3 HP · No repeating your previous move!</i>",
		d.round, d.stake,
		p1Status, html.EscapeString(d.p1.name), formatDuelHearts(d.p1HP),
		p2Status, opp, formatDuelHearts(d.p2HP),
		summary,
	)
}

func renderDuelKeyboard(d *duelGame) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "💣 Cannon", CallbackData: encodeCallbackData("game_duel", map[string]string{"id": d.id, "m": "cannon"})},
				{Text: "🛡️ Shield", CallbackData: encodeCallbackData("game_duel", map[string]string{"id": d.id, "m": "shield"})},
				{Text: "🕸️ Net", CallbackData: encodeCallbackData("game_duel", map[string]string{"id": d.id, "m": "net"})},
			},
			{
				{Text: "🔱 Trident", CallbackData: encodeCallbackData("game_duel", map[string]string{"id": d.id, "m": "trident"})},
				{Text: "🌊 Wave", CallbackData: encodeCallbackData("game_duel", map[string]string{"id": d.id, "m": "wave"})},
			},
		},
	}
}

func (moduleStruct) cmdDuel(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "⚔️ Sea Duels can only be played in groups!", nil)
		return ext.EndGroups
	}

	var stake int64 = 25
	for _, arg := range ctx.Args()[1:] {
		if v, err := strconv.ParseInt(arg, 10, 64); err == nil && (v == 25 || v == 50 || v == 100) {
			stake = v
		}
	}

	var p2 gamePlayer
	targetID := extraction.ExtractUser(b, ctx)
	if targetID != 0 && targetID != sender.Id && targetID != b.Id {
		if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.From.Id == targetID && !msg.ReplyToMessage.From.IsBot {
			p2 = gamePlayer{id: targetID, name: playerDisplayName(msg.ReplyToMessage.From)}
		} else if uname, name, ok := user.GetUserInfoById(targetID); ok {
			disp := name
			if uname != "" {
				disp = "@" + uname
			}
			if disp == "" {
				disp = fmt.Sprintf("User %d", targetID)
			}
			p2 = gamePlayer{id: targetID, name: disp}
		} else {
			p2 = gamePlayer{id: targetID, name: fmt.Sprintf("User %d", targetID)}
		}
	}

	d := &duelGame{
		id:     strconv.FormatInt(time.Now().UnixNano(), 36),
		chatID: chat.Id,
		p1:     gamePlayer{id: sender.Id, name: playerDisplayName(sender)},
		p2:     p2,
		stake:  stake,
		p1HP:   3,
		p2HP:   3,
		round:  1,
	}

	defaultSocialGames.mu.Lock()
	defaultSocialGames.duels[d.id] = d
	defaultSocialGames.mu.Unlock()

	kb := renderDuelKeyboard(d)
	sent, err := msg.Reply(b, renderDuelText(d), &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	if err != nil {
		defaultSocialGames.mu.Lock()
		delete(defaultSocialGames.duels, d.id)
		defaultSocialGames.mu.Unlock()
		return ext.EndGroups
	}

	defaultSocialGames.mu.Lock()
	if cur, ok := defaultSocialGames.duels[d.id]; ok && cur == d {
		d.messageID = sent.MessageId
		d.expiryTmr = time.AfterFunc(90*time.Second, func() {
			defaultSocialGames.mu.Lock()
			cur, exists := defaultSocialGames.duels[d.id]
			if !exists {
				defaultSocialGames.mu.Unlock()
				return
			}
			delete(defaultSocialGames.duels, d.id)
			msgID := cur.messageID
			defaultSocialGames.mu.Unlock()
			editGameMessage(b, chat.Id, msgID, "⚔️ <b>SEA DUEL</b> expired — nobody stepped up in time.", nil)
		})
	}
	defaultSocialGames.mu.Unlock()
	return ext.EndGroups
}

func (moduleStruct) cbDuel(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_duel")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	id, _ := decoded.Field("id")
	move, _ := decoded.Field("m")
	if move != "cannon" && move != "shield" && move != "net" && move != "trident" && move != "wave" {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultSocialGames.mu.Lock()
	d, exists := defaultSocialGames.duels[id]
	if !exists {
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This Sea Duel has already ended."})
		return ext.EndGroups
	}

	uid := query.From.Id
	uname := playerDisplayName(&query.From)
	switch {
	case uid == d.p1.id:
		if d.p1LastMove != "" && move == d.p1LastMove {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: fmt.Sprintf("You used %s last round — pick a different move!", duelMoveLabel(move))})
			return ext.EndGroups
		}
		d.p1Move = move
	case d.p2.id == 0:
		d.p2 = gamePlayer{id: uid, name: uname}
		d.p2Move = move
	case uid == d.p2.id:
		if d.p2LastMove != "" && move == d.p2LastMove {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: fmt.Sprintf("You used %s last round — pick a different move!", duelMoveLabel(move))})
			return ext.EndGroups
		}
		d.p2Move = move
	default:
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This duel is between other sailors!"})
		return ext.EndGroups
	}

	if d.p1Move != "" && d.p2Move != "" {
		res := resolveDuelWinner(d.p1Move, d.p2Move)
		m1, m2 := d.p1Move, d.p2Move
		d.p1LastMove = m1
		d.p2LastMove = m2
		d.p1Move = ""
		d.p2Move = ""

		switch res {
		case 1:
			d.p2HP--
			d.lastSummary = fmt.Sprintf("💥 R%d: %s (%s) hits %s (%s)!", d.round, html.EscapeString(d.p1.name), duelMoveLabel(m1), html.EscapeString(d.p2.name), duelMoveLabel(m2))
		case 2:
			d.p1HP--
			d.lastSummary = fmt.Sprintf("💥 R%d: %s (%s) hits %s (%s)!", d.round, html.EscapeString(d.p2.name), duelMoveLabel(m2), html.EscapeString(d.p1.name), duelMoveLabel(m1))
		default:
			d.lastSummary = fmt.Sprintf("🤝 R%d: Both chose %s — clash!", d.round, duelMoveLabel(m1))
		}

		if d.p1HP <= 0 || d.p2HP <= 0 {
			if d.expiryTmr != nil {
				d.expiryTmr.Stop()
			}
			delete(defaultSocialGames.duels, id)
			msgID := d.messageID
			chatID := d.chatID
			p1, p2 := d.p1, d.p2
			p1HP, p2HP := d.p1HP, d.p2HP
			stake := d.stake
			summary := d.lastSummary
			defaultSocialGames.mu.Unlock()

			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "⚔️ Final blow!"})
			var outcome string
			if p2HP <= 0 {
				crew.RecordDuelWin(chatID, p1.id, p1.name, "", stake)
				outcome = fmt.Sprintf("🏆 <b>%s</b> wins +%d Harbour Points!", html.EscapeString(p1.name), stake)
			} else {
				crew.RecordDuelWin(chatID, p2.id, p2.name, "", stake)
				outcome = fmt.Sprintf("🏆 <b>%s</b> wins +%d Harbour Points!", html.EscapeString(p2.name), stake)
			}
			finalText := fmt.Sprintf(
				"⚔️ <b>SEA DUEL COMPLETE</b>\n\n%s %s\n%s %s\n\n%s\n%s",
				html.EscapeString(p1.name), formatDuelHearts(p1HP),
				html.EscapeString(p2.name), formatDuelHearts(p2HP),
				summary, outcome,
			)
			editGameMessage(b, chatID, msgID, finalText, nil)
			return ext.EndGroups
		}

		d.round++
		if d.expiryTmr != nil {
			d.expiryTmr.Reset(90 * time.Second)
		}
		text := renderDuelText(d)
		kb := renderDuelKeyboard(d)
		msgID := d.messageID
		chatID := d.chatID
		defaultSocialGames.mu.Unlock()

		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "⚔️ Round resolved!"})
		editGameMessage(b, chatID, msgID, text, &kb)
		return ext.EndGroups
	}

	text := renderDuelText(d)
	kb := renderDuelKeyboard(d)
	msgID := d.messageID
	chatID := d.chatID
	defaultSocialGames.mu.Unlock()

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: fmt.Sprintf("Selected %s!", duelMoveLabel(move))})
	editGameMessage(b, chatID, msgID, text, &kb)
	return ext.EndGroups
}

// ---------- /chain (Drop-in Word Chain) ----------

func (m *socialGamesManager) resetChainIdleTimerLocked(b *gotgbot.Bot, c *wordChainGame) {
	if c.idleTmr != nil {
		c.idleTmr.Stop()
	}
	if b == nil {
		return
	}
	chatID := c.chatID
	c.idleTmr = time.AfterFunc(abandonedGameTimeout, func() {
		m.mu.Lock()
		cur, ok := m.chains[chatID]
		if !ok || cur != c {
			m.mu.Unlock()
			return
		}
		count := cur.count
		delete(m.chains, chatID)
		m.mu.Unlock()
		_, _ = b.SendMessage(chatID, fmt.Sprintf("⏰ <b>WORD CHAIN</b> auto-aborted after 10 minutes of inactivity (reached %d words).", count), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	})
}

func (m *socialGamesManager) resetSpyIdleTimerLocked(b *gotgbot.Bot, g *spyGame) {
	if g.idleTmr != nil {
		g.idleTmr.Stop()
	}
	if b == nil {
		return
	}
	chatID := g.chatID
	g.idleTmr = time.AfterFunc(abandonedGameTimeout, func() {
		m.mu.Lock()
		cur, ok := m.spies[chatID]
		if !ok || cur != g {
			m.mu.Unlock()
			return
		}
		msgID := cur.messageID
		delete(m.spies, chatID)
		m.mu.Unlock()
		editGameMessage(b, chatID, msgID, "⏰ <b>DEEP SEA SPY</b> auto-aborted after 10 minutes of inactivity.", nil)
	})
}

func (moduleStruct) cmdChain(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🔗 Word Chain is made for group chats!", nil)
		return ext.EndGroups
	}

	args := ctx.Args()[1:]
	if len(args) > 0 && strings.ToLower(args[0]) == "stop" {
		if stopSocialGames(chat.Id, user.Id, chat_status.IsUserAdmin(b, chat.Id, user.Id)) {
			_, _ = msg.Reply(b, "⚓ Word Chain stopped!", nil)
		} else {
			_, _ = msg.Reply(b, "🐟 No active Word Chain you can stop.", nil)
		}
		return ext.EndGroups
	}

	defaultSocialGames.mu.Lock()
	if cur, exists := defaultSocialGames.chains[chat.Id]; exists {
		nextChar := strings.ToUpper(string(cur.lastWord[len(cur.lastWord)-1]))
		count := cur.count
		last := strings.ToUpper(cur.lastWord)
		defaultSocialGames.mu.Unlock()
		_, _ = msg.Reply(b, fmt.Sprintf("🔗 Word Chain already running (%d words)! Last: <code>%s</code> — send a word starting with <code>%s</code>.", count, last, nextChar), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	seed := sealWordTargets[defaultSocialGames.randIntN(len(sealWordTargets))]
	c := &wordChainGame{
		chatID:    chat.Id,
		hostID:    user.Id,
		lastWord:  seed,
		count:     1,
		usedWords: map[string]bool{seed: true},
	}
	defaultSocialGames.chains[chat.Id] = c
	defaultSocialGames.resetChainIdleTimerLocked(b, c)
	defaultSocialGames.mu.Unlock()

	nextChar := strings.ToUpper(string(seed[len(seed)-1]))
	_, _ = msg.Reply(b, fmt.Sprintf(
		"🔗 <b>WORD CHAIN STARTED!</b>\n\nSeed word: <code>%s</code>\nAnyone can jump in — send a valid 3+ letter word starting with <code>%s</code>!\n<i>Every 5-word milestone earns +10 pts. Use /endgame to stop.</i>",
		strings.ToUpper(seed), nextChar,
	), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func (m *gamesManager) processWordChainDummy() {}

func (m *socialGamesManager) processWordChain(chatID, userID int64, userName, username, raw string) (handled bool, replyText string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	c, ok := m.chains[chatID]
	if !ok {
		return false, ""
	}
	if c.lastUser == userID {
		return false, ""
	}

	word := strings.ToLower(strings.TrimSpace(raw))
	if len(word) < 3 || strings.ContainsAny(word, " \t\n") || strings.HasPrefix(word, "/") {
		return false, ""
	}
	need := c.lastWord[len(c.lastWord)-1]
	if word[0] != need || c.usedWords[word] || !isValidEnglishWord(word) {
		return false, ""
	}

	c.usedWords[word] = true
	c.lastWord = word
	c.lastUser = userID
	c.count++

	nextChar := strings.ToUpper(string(word[len(word)-1]))
	if c.count%5 == 0 {
		crew.RecordBonusPoints(chatID, userID, userName, username, 10, false)
		return true, fmt.Sprintf("🔗 <b>%d-word streak!</b> (+10 pts to %s) · Next letter: <code>%s</code>", c.count, html.EscapeString(userName), nextChar)
	}
	return true, fmt.Sprintf("🔗 <code>%s</code> ✓ · Next: <code>%s</code>", strings.ToUpper(word), nextChar)
}

// ---------- /spy (Deep Sea Spy) ----------

func renderSpyLobby(g *spyGame) (string, gotgbot.InlineKeyboardMarkup) {
	var names []string
	for i, p := range g.players {
		names = append(names, fmt.Sprintf("%d. %s", i+1, html.EscapeString(p.name)))
	}
	text := fmt.Sprintf(
		"🕵️ <b>DEEP SEA SPY — Lobby</b>\n\n"+
			"Everyone gets the <b>Theme</b>, but only the Crew knows the <b>Secret Word</b> — the Spy has to blend in!\n"+
			"<i>Roles are revealed privately via in-chat Whisper — no PM needed!</i>\n\n"+
			"<b>Players (%d/10):</b>\n%s",
		len(g.players), strings.Join(names, "\n"),
	)
	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🦭 Join", CallbackData: encodeCallbackData("game_spy", map[string]string{"a": "join", "c": strconv.FormatInt(g.chatID, 10)})},
				{Text: "⚓ Start (min 3)", CallbackData: encodeCallbackData("game_spy", map[string]string{"a": "start", "c": strconv.FormatInt(g.chatID, 10)})},
			},
		},
	}
	return text, kb
}

func renderSpyVoting(g *spyGame) (string, gotgbot.InlineKeyboardMarkup) {
	rows := [][]gotgbot.InlineKeyboardButton{
		{
			{
				Text:         "🔍 Reveal My Role (Whisper)",
				Style:        "primary",
				CallbackData: encodeCallbackData("game_spy", map[string]string{"a": "role", "c": strconv.FormatInt(g.chatID, 10)}),
			},
		},
	}
	for _, p := range g.players {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{
				Text:         fmt.Sprintf("Vote: %s (%d)", p.name, countVotesFor(g.votes, p.id)),
				CallbackData: encodeCallbackData("game_spy", map[string]string{"a": "vote", "c": strconv.FormatInt(g.chatID, 10), "t": strconv.FormatInt(p.id, 10)}),
			},
		})
	}
	if len(g.votes) >= 2 {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{
				Text:         "✅ Finish Voting Now",
				Style:        "success",
				CallbackData: encodeCallbackData("game_spy", map[string]string{"a": "finish", "c": strconv.FormatInt(g.chatID, 10)}),
			},
		})
	}
	text := fmt.Sprintf(
		"🕵️ <b>DEEP SEA SPY — Question &amp; Vote!</b>\n\n"+
			"1. Tap <b>Reveal My Role</b> above (only you can see the popup).\n"+
			"2. Ask quick questions in chat, then vote out the Spy (%d/%d voted).",
		len(g.votes), len(g.players),
	)
	return text, gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func countVotesFor(votes map[int64]int64, suspectID int64) int {
	n := 0
	for _, v := range votes {
		if v == suspectID {
			n++
		}
	}
	return n
}

func (moduleStruct) cmdSpy(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🕵️ Deep Sea Spy can only be played in groups!", nil)
		return ext.EndGroups
	}

	defaultSocialGames.mu.Lock()
	if _, exists := defaultSocialGames.spies[chat.Id]; exists {
		defaultSocialGames.mu.Unlock()
		_, _ = msg.Reply(b, "🕵️ A Deep Sea Spy round is already active here! Use /endgame to stop it.", nil)
		return ext.EndGroups
	}
	g := &spyGame{
		chatID:  chat.Id,
		hostID:  user.Id,
		phase:   spyLobby,
		players: []gamePlayer{{id: user.Id, name: playerDisplayName(user)}},
		votes:   make(map[int64]int64),
	}
	defaultSocialGames.spies[chat.Id] = g
	defaultSocialGames.mu.Unlock()

	text, kb := renderSpyLobby(g)
	sent, err := msg.Reply(b, text, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML, ReplyMarkup: kb})
	if err != nil {
		defaultSocialGames.mu.Lock()
		delete(defaultSocialGames.spies, chat.Id)
		defaultSocialGames.mu.Unlock()
		return ext.EndGroups
	}
	defaultSocialGames.mu.Lock()
	g.messageID = sent.MessageId
	defaultSocialGames.resetSpyIdleTimerLocked(b, g)
	defaultSocialGames.mu.Unlock()
	return ext.EndGroups
}

func (moduleStruct) cbSpy(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_spy")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	action, _ := decoded.Field("a")
	chatStr, _ := decoded.Field("c")
	chatID, err := strconv.ParseInt(chatStr, 10, 64)
	if err != nil {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultSocialGames.mu.Lock()
	g, exists := defaultSocialGames.spies[chatID]
	if !exists {
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This Deep Sea Spy round has ended."})
		return ext.EndGroups
	}

	switch action {
	case "join":
		if g.phase != spyLobby {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Game already started!"})
			return ext.EndGroups
		}
		for _, p := range g.players {
			if p.id == query.From.Id {
				defaultSocialGames.mu.Unlock()
				_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "You're already in!"})
				return ext.EndGroups
			}
		}
		if len(g.players) >= 10 {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Lobby is full (max 10)!"})
			return ext.EndGroups
		}
		g.players = append(g.players, gamePlayer{id: query.From.Id, name: playerDisplayName(&query.From)})
		defaultSocialGames.resetSpyIdleTimerLocked(b, g)
		text, kb := renderSpyLobby(g)
		msgID := g.messageID
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🦭 Joined!"})
		editGameMessage(b, chatID, msgID, text, &kb)

	case "start":
		if g.phase != spyLobby {
			defaultSocialGames.mu.Unlock()
			return ext.EndGroups
		}
		if query.From.Id != g.hostID {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only the host can start!"})
			return ext.EndGroups
		}
		if len(g.players) < 3 {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Need at least 3 players!"})
			return ext.EndGroups
		}
		g.phase = spyVoting
		spy := g.players[defaultSocialGames.randIntN(len(g.players))]
		g.spyID = spy.id
		picked := spyPrompts[defaultSocialGames.randIntN(len(spyPrompts))]
		g.theme = picked.theme
		g.word = picked.word
		msgID := g.messageID
		defaultSocialGames.resetSpyIdleTimerLocked(b, g)
		text, kb := renderSpyVoting(g)
		defaultSocialGames.mu.Unlock()

		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🕵️ Round started! Tap 'Reveal My Role'!"})
		editGameMessage(b, chatID, msgID, text, &kb)

	case "role":
		if g.phase != spyVoting {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Game hasn't started yet!"})
			return ext.EndGroups
		}
		inGame := false
		for _, p := range g.players {
			if p.id == query.From.Id {
				inGame = true
				break
			}
		}
		if !inGame {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
				Text:      "🔒 Only players in this round have a secret role!",
				ShowAlert: true,
			})
			return ext.EndGroups
		}
		alertText := fmt.Sprintf("🎯 Theme: %s\n🔑 Secret Word: %s\n\nFind the Spy among the crew!", g.theme, g.word)
		if query.From.Id == g.spyID {
			alertText = fmt.Sprintf("🕵️ YOU ARE THE SPY!\n\n🎯 Theme: %s\n🔑 Secret Word: ???\n\nBlend in and figure it out!", g.theme)
		}
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      alertText,
			ShowAlert: true,
		})

	case "finish":
		if g.phase != spyVoting {
			defaultSocialGames.mu.Unlock()
			return ext.EndGroups
		}
		if query.From.Id != g.hostID && !chat_status.IsUserAdmin(b, chatID, query.From.Id) {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only the host or an admin can end voting early!"})
			return ext.EndGroups
		}
		if len(g.votes) < 2 {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Need at least 2 votes first!"})
			return ext.EndGroups
		}
		if g.idleTmr != nil {
			g.idleTmr.Stop()
		}
		var topSuspect gamePlayer
		topCount := -1
		for _, p := range g.players {
			c := countVotesFor(g.votes, p.id)
			if c > topCount {
				topCount = c
				topSuspect = p
			}
		}
		var spyPlayer gamePlayer
		for _, p := range g.players {
			if p.id == g.spyID {
				spyPlayer = p
				break
			}
		}
		theme := g.theme
		word := g.word
		msgID := g.messageID
		players := append([]gamePlayer(nil), g.players...)
		delete(defaultSocialGames.spies, chatID)
		defaultSocialGames.mu.Unlock()

		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🗳️ Voting closed!"})
		if topSuspect.id == spyPlayer.id {
			for _, p := range players {
				if p.id != spyPlayer.id {
					crew.RecordBonusPoints(chatID, p.id, p.name, "", 40, true)
				}
			}
			editGameMessage(b, chatID, msgID, fmt.Sprintf(
				"🎉 <b>CREW WINS!</b>\n\n🕵️ <b>%s</b> was caught as the Spy!\n🎯 Theme: <b>%s</b> · 🔑 Word: <b>%s</b> (+40 pts to crew)",
				html.EscapeString(spyPlayer.name), html.EscapeString(theme), html.EscapeString(word),
			), nil)
		} else {
			crew.RecordBonusPoints(chatID, spyPlayer.id, spyPlayer.name, "", 60, true)
			editGameMessage(b, chatID, msgID, fmt.Sprintf(
				"🦈 <b>THE SPY ESCAPED!</b>\n\nYou voted out <b>%s</b>, but <b>%s</b> was the Spy!\n🎯 Theme: <b>%s</b> · 🔑 Word: <b>%s</b> (+60 pts to Spy)",
				html.EscapeString(topSuspect.name), html.EscapeString(spyPlayer.name), html.EscapeString(theme), html.EscapeString(word),
			), nil)
		}
		return ext.EndGroups

	case "vote":
		if g.phase != spyVoting {
			defaultSocialGames.mu.Unlock()
			return ext.EndGroups
		}
		targetStr, _ := decoded.Field("t")
		suspectID, err := strconv.ParseInt(targetStr, 10, 64)
		if err != nil {
			defaultSocialGames.mu.Unlock()
			return ext.EndGroups
		}
		inGame := false
		for _, p := range g.players {
			if p.id == query.From.Id {
				inGame = true
				break
			}
		}
		if !inGame {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only players in this round can vote!"})
			return ext.EndGroups
		}
		g.votes[query.From.Id] = suspectID

		if len(g.votes) >= len(g.players) {
			if g.idleTmr != nil {
				g.idleTmr.Stop()
			}
			// Tally highest votes
			var topSuspect gamePlayer
			topCount := -1
			for _, p := range g.players {
				c := countVotesFor(g.votes, p.id)
				if c > topCount {
					topCount = c
					topSuspect = p
				}
			}
			var spyPlayer gamePlayer
			for _, p := range g.players {
				if p.id == g.spyID {
					spyPlayer = p
					break
				}
			}
			theme := g.theme
			word := g.word
			msgID := g.messageID
			players := append([]gamePlayer(nil), g.players...)
			delete(defaultSocialGames.spies, chatID)
			defaultSocialGames.mu.Unlock()

			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🗳️ Final vote cast!"})
			if topSuspect.id == spyPlayer.id {
				for _, p := range players {
					if p.id != spyPlayer.id {
						crew.RecordBonusPoints(chatID, p.id, p.name, "", 40, true)
					}
				}
				editGameMessage(b, chatID, msgID, fmt.Sprintf(
					"🎉 <b>CREW WINS!</b>\n\n🕵️ <b>%s</b> was caught as the Spy!\n🎯 Theme: <b>%s</b> · 🔑 Word: <b>%s</b> (+40 pts to crew)",
					html.EscapeString(spyPlayer.name), html.EscapeString(theme), html.EscapeString(word),
				), nil)
			} else {
				crew.RecordBonusPoints(chatID, spyPlayer.id, spyPlayer.name, "", 60, true)
				editGameMessage(b, chatID, msgID, fmt.Sprintf(
					"🦈 <b>THE SPY ESCAPED!</b>\n\nYou voted out <b>%s</b>, but <b>%s</b> was the Spy!\n🎯 Theme: <b>%s</b> · 🔑 Word: <b>%s</b> (+60 pts to Spy)",
					html.EscapeString(topSuspect.name), html.EscapeString(spyPlayer.name), html.EscapeString(theme), html.EscapeString(word),
				), nil)
			}
			return ext.EndGroups
		}

		defaultSocialGames.resetSpyIdleTimerLocked(b, g)
		text, kb := renderSpyVoting(g)
		msgID := g.messageID
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🗳️ Vote recorded!"})
		editGameMessage(b, chatID, msgID, text, &kb)
	default:
		defaultSocialGames.mu.Unlock()
	}
	return ext.EndGroups
}

func (moduleStruct) handleSocialInput(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if user.IsBot || !isGroupChat(chat) || strings.TrimSpace(msg.Text) == "" {
		return ext.ContinueGroups
	}
	if handled, replyText := defaultSocialGames.processWordChain(chat.Id, user.Id, playerDisplayName(user), user.Username, msg.Text); handled && replyText != "" {
		defaultSocialGames.mu.Lock()
		if cur, ok := defaultSocialGames.chains[chat.Id]; ok {
			defaultSocialGames.resetChainIdleTimerLocked(b, cur)
		}
		defaultSocialGames.mu.Unlock()
		_, _ = msg.Reply(b, replyText, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}
	return ext.ContinueGroups
}

func stopSocialGames(chatID, userID int64, isAdmin bool) bool {
	defaultSocialGames.mu.Lock()
	defer defaultSocialGames.mu.Unlock()
	stopped := false
	if c, ok := defaultSocialGames.chains[chatID]; ok && (isAdmin || c.hostID == userID) {
		if c.idleTmr != nil {
			c.idleTmr.Stop()
		}
		delete(defaultSocialGames.chains, chatID)
		stopped = true
	}
	if s, ok := defaultSocialGames.spies[chatID]; ok && (isAdmin || s.hostID == userID) {
		if s.lobbyTmr != nil {
			s.lobbyTmr.Stop()
		}
		if s.idleTmr != nil {
			s.idleTmr.Stop()
		}
		delete(defaultSocialGames.spies, chatID)
		stopped = true
	}
	if h, ok := defaultSocialGames.heists[chatID]; ok && (isAdmin || h.hostID == userID) {
		if h.tmr != nil {
			h.tmr.Stop()
		}
		delete(defaultSocialGames.heists, chatID)
		stopped = true
	}
	return stopped
}

// ---------- /heist (Cooperative Crew Heist) ----------

var heistRoles = []string{"Lookout", "Vault Cracker", "Submarine Driver", "Distraction Seal", "Sonar Tech", "Escape Diver", "Decoy Captain", "Loot Carrier"}

func renderHeistLobby(h *heistGame) (string, gotgbot.InlineKeyboardMarkup) {
	var names []string
	for i, p := range h.players {
		names = append(names, fmt.Sprintf("%d. %s", i+1, html.EscapeString(p.name)))
	}
	text := fmt.Sprintf(
		"🏴‍☠️ <b>SUNKEN VAULT HEIST — Lobby</b>\n\n"+
			"Rally a crew (`2–8` sailors) in 30s to raid the Sunken Vault!\n\n"+
			"<b>Crew (%d/8):</b>\n%s",
		len(h.players), strings.Join(names, "\n"),
	)
	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🏴‍☠️ Join Heist", Style: "primary", CallbackData: encodeCallbackData("game_heist", map[string]string{"a": "join", "c": strconv.FormatInt(h.chatID, 10)})},
				{Text: "⚡ Launch Now", Style: "success", CallbackData: encodeCallbackData("game_heist", map[string]string{"a": "start", "c": strconv.FormatInt(h.chatID, 10)})},
			},
		},
	}
	return text, kb
}

func (m *socialGamesManager) resolveHeist(b *gotgbot.Bot, chatID int64) {
	m.mu.Lock()
	h, exists := m.heists[chatID]
	if !exists {
		m.mu.Unlock()
		return
	}
	if h.tmr != nil {
		h.tmr.Stop()
	}
	delete(m.heists, chatID)
	players := append([]gamePlayer(nil), h.players...)
	msgID := h.messageID
	success := m.randIntN(100) < 70
	basePayout := int64(30 + m.randIntN(46))
	mvpIdx := 0
	if len(players) > 0 {
		mvpIdx = m.randIntN(len(players))
	}
	m.mu.Unlock()

	if len(players) < 2 {
		editGameMessage(b, chatID, msgID, "🏴‍☠️ <b>HEIST CANCELLED</b> — need at least 2 sailors to crack the Sunken Vault.", nil)
		return
	}

	var lines []string
	if success {
		for i, p := range players {
			role := heistRoles[i%len(heistRoles)]
			pts := basePayout
			tag := ""
			if i == mvpIdx {
				pts += 20
				tag = " 🌟 MVP"
			}
			crew.RecordBonusPoints(chatID, p.id, p.name, "", pts, false)
			lines = append(lines, fmt.Sprintf("• <b>%s</b> (%s)%s — +%d pts", html.EscapeString(p.name), role, tag, pts))
		}
		editGameMessage(b, chatID, msgID, fmt.Sprintf(
			"💎 <b>VAULT CRACKED!</b>\n\nThe crew escaped with the treasure!\n\n%s",
			strings.Join(lines, "\n"),
		), nil)
		return
	}

	for i, p := range players {
		role := heistRoles[i%len(heistRoles)]
		crew.RecordBonusPoints(chatID, p.id, p.name, "", 5, false)
		lines = append(lines, fmt.Sprintf("• <b>%s</b> (%s) — +5 pts", html.EscapeString(p.name), role))
	}
	editGameMessage(b, chatID, msgID, fmt.Sprintf(
		"🐙 <b>KRAKEN ALARM TRIGGERED!</b>\n\nThe crew swam for their lives (+5 consolation pts):\n\n%s",
		strings.Join(lines, "\n"),
	), nil)
}

func (moduleStruct) cmdHeist(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🏴‍☠️ Heists can only be launched in group chats!", nil)
		return ext.EndGroups
	}

	defaultSocialGames.mu.Lock()
	if _, exists := defaultSocialGames.heists[chat.Id]; exists {
		defaultSocialGames.mu.Unlock()
		_, _ = msg.Reply(b, "🏴‍☠️ A Sunken Vault Heist is already recruiting here!", nil)
		return ext.EndGroups
	}
	h := &heistGame{
		chatID:  chat.Id,
		hostID:  user.Id,
		players: []gamePlayer{{id: user.Id, name: playerDisplayName(user)}},
	}
	defaultSocialGames.heists[chat.Id] = h
	text, kb := renderHeistLobby(h)
	defaultSocialGames.mu.Unlock()

	sent, err := msg.Reply(b, text, &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	if err != nil {
		defaultSocialGames.mu.Lock()
		delete(defaultSocialGames.heists, chat.Id)
		defaultSocialGames.mu.Unlock()
		return ext.EndGroups
	}
	defaultSocialGames.mu.Lock()
	if cur, ok := defaultSocialGames.heists[chat.Id]; ok && cur == h {
		h.messageID = sent.MessageId
		h.tmr = time.AfterFunc(30*time.Second, func() {
			defaultSocialGames.resolveHeist(b, chat.Id)
		})
	}
	defaultSocialGames.mu.Unlock()
	return ext.EndGroups
}

func (moduleStruct) cbHeist(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_heist")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	action, _ := decoded.Field("a")
	chatStr, _ := decoded.Field("c")
	chatID, err := strconv.ParseInt(chatStr, 10, 64)
	if err != nil {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultSocialGames.mu.Lock()
	h, exists := defaultSocialGames.heists[chatID]
	if !exists {
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This heist has already ended."})
		return ext.EndGroups
	}

	switch action {
	case "join":
		for _, p := range h.players {
			if p.id == query.From.Id {
				defaultSocialGames.mu.Unlock()
				_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "You're already in the crew!"})
				return ext.EndGroups
			}
		}
		if len(h.players) >= 8 {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Heist crew is full (max 8)!"})
			return ext.EndGroups
		}
		h.players = append(h.players, gamePlayer{id: query.From.Id, name: playerDisplayName(&query.From)})
		text, kb := renderHeistLobby(h)
		msgID := h.messageID
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🏴‍☠️ Joined the heist!"})
		editGameMessage(b, chatID, msgID, text, &kb)
	case "start":
		if query.From.Id != h.hostID {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only the host can launch early!"})
			return ext.EndGroups
		}
		if len(h.players) < 2 {
			defaultSocialGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Need at least 2 sailors!"})
			return ext.EndGroups
		}
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "⚡ Launching heist!"})
		defaultSocialGames.resolveHeist(b, chatID)
	default:
		defaultSocialGames.mu.Unlock()
	}
	return ext.EndGroups
}

// ---------- /whisper ----------

func (m *socialGamesManager) saveWhisper(fromID int64, fromName string, toID int64, toName, text string) *whisperEntry {
	return m.saveWhisperTarget(fromID, fromName, toID, "", toName, text)
}

func (m *socialGamesManager) clearAnonymousWhispers() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := 0
	for k, v := range m.whispers {
		if v != nil && v.isAnonymous {
			delete(m.whispers, k)
			removed++
		}
	}
	return removed
}

func (m *socialGamesManager) saveWhisperTarget(fromID int64, fromName string, toID int64, toUsername, toName, text string) *whisperEntry {
	return m.saveWhisperInternal(fromID, fromName, toID, toUsername, toName, text, false)
}

func (m *socialGamesManager) saveAnonymousWhisper(fromID, toID int64, toUsername, toName, text string) *whisperEntry {
	return m.saveWhisperInternal(fromID, "Anonymous", toID, toUsername, toName, text, true)
}

func (m *socialGamesManager) saveWhisperInternal(fromID int64, fromName string, toID int64, toUsername, toName, text string, isAnonymous bool) *whisperEntry {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	if len(m.whispers) >= 400 {
		for k, v := range m.whispers {
			if now.Sub(v.createdAt) > 24*time.Hour {
				delete(m.whispers, k)
			}
		}
	}

	w := &whisperEntry{
		id:          strconv.FormatInt(now.UnixNano(), 36),
		fromID:      fromID,
		fromName:    fromName,
		toID:        toID,
		toUsername:  strings.ToLower(strings.TrimPrefix(strings.TrimSpace(toUsername), "@")),
		toName:      toName,
		text:        text,
		isAnonymous: isAnonymous,
		createdAt:   now,
	}
	m.whispers[w.id] = w
	return w
}

func (m *socialGamesManager) readWhisper(id string, viewerID int64, viewerUsername ...string) (alert string, allowed bool, found bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.whispers[id]
	if !ok {
		return "💨 This whisper has faded into the ocean.", false, false
	}
	vUname := ""
	if len(viewerUsername) > 0 {
		vUname = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(viewerUsername[0]), "@"))
	}
	isSender := viewerID != 0 && viewerID == w.fromID
	isTargetID := w.toID != 0 && viewerID == w.toID
	isTargetUsername := w.toUsername != "" && vUname != "" && vUname == w.toUsername
	if !isSender && !isTargetID && !isTargetUsername {
		if w.isAnonymous {
			return fmt.Sprintf("🔒 Private confession for %s.", w.toName), false, true
		}
		return fmt.Sprintf("🔒 Private whisper between %s and %s.", w.fromName, w.toName), false, true
	}
	if w.isAnonymous {
		return fmt.Sprintf("🤫 Anonymous Confession:\n\n%s", w.text), true, true
	}
	return fmt.Sprintf("🤫 Whisper from %s:\n\n%s", w.fromName, w.text), true, true
}

func (moduleStruct) cmdWhisper(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🤫 Use /whisper in a group chat by replying to someone or mentioning @username!", nil)
		return ext.EndGroups
	}

	targetID, secretText := extraction.ExtractUserAndText(b, ctx)
	secretText = strings.TrimSpace(secretText)
	if targetID == 0 || secretText == "" {
		_, _ = msg.Reply(b, "🤫 <b>How to whisper:</b>\n• Reply to someone: <code>/whisper secret text</code>\n• Or mention: <code>/whisper @user secret text</code>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	if targetID == sender.Id {
		_, _ = msg.Reply(b, "🤫 You don't need a whisper to talk to yourself!", nil)
		return ext.EndGroups
	}
	if targetID == b.Id {
		_, _ = msg.Reply(b, "🦭 My flippers are sealed, I promise!", nil)
		return ext.EndGroups
	}
	if len([]rune(secretText)) > 170 {
		_, _ = msg.Reply(b, "🤫 Keep whispers under <b>170 characters</b> so Telegram displays the full popup!", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	targetName := fmt.Sprintf("User %d", targetID)
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.From.Id == targetID {
		if msg.ReplyToMessage.From.IsBot {
			_, _ = msg.Reply(b, "🤖 Bots can't read whispers!", nil)
			return ext.EndGroups
		}
		targetName = playerDisplayName(msg.ReplyToMessage.From)
	} else if uname, name, ok := user.GetUserInfoById(targetID); ok {
		if uname != "" {
			targetName = "@" + uname
		} else if name != "" {
			targetName = name
		}
	}

	w := defaultSocialGames.saveWhisper(sender.Id, playerDisplayName(sender), targetID, targetName, secretText)
	// Best-effort delete of the /whisper command so the secret text doesn't stay visible in chat.
	_, _ = b.DeleteMessage(chat.Id, msg.MessageId, nil)

	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{
					Text:         "👁️ Read Whisper",
					Style:        "primary",
					CallbackData: encodeCallbackData("game_wh", map[string]string{"id": w.id}),
				},
			},
		},
	}
	_, _ = b.SendMessage(chat.Id, fmt.Sprintf(
		"🤫 <b>Whisper</b> from <b>%s</b> → <b>%s</b>",
		html.EscapeString(w.fromName), html.EscapeString(w.toName),
	), &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	return ext.EndGroups
}

func (moduleStruct) cbWhisper(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_wh")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	id, _ := decoded.Field("id")
	alert, _, _ := defaultSocialGames.readWhisper(id, query.From.Id, query.From.Username)
	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
		Text:      alert,
		ShowAlert: true,
	})
	return ext.EndGroups
}

func parseInlineWhisperQuery(raw string) (targetUname, secretText string, ok bool) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return "", "", false
	}
	fields := strings.Fields(q)
	if len(fields) < 2 {
		return "", "", false
	}
	targetUname = strings.TrimPrefix(fields[0], "@")
	if targetUname == "" {
		return "", "", false
	}
	// Preserve original spacing in the secret message after the first token.
	idx := strings.Index(q, fields[0])
	secretText = strings.TrimSpace(q[idx+len(fields[0]):])
	if secretText == "" {
		return "", "", false
	}
	return targetUname, secretText, true
}

func (moduleStruct) inlineWhisper(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.InlineQuery == nil {
		return ext.EndGroups
	}
	iq := ctx.InlineQuery
	cacheOne := int64(1)
	cacheZero := int64(0)
	targetUname, secretText, ok := parseInlineWhisperQuery(iq.Query)
	if !ok {
		_, _ = iq.Answer(b, []gotgbot.InlineQueryResult{}, &gotgbot.AnswerInlineQueryOpts{
			IsPersonal: true,
			CacheTime:  &cacheOne,
			Button: &gotgbot.InlineQueryResultsButton{
				Text:           "🤫 Type: @username your secret message",
				StartParameter: "whisper_help",
			},
		})
		return ext.EndGroups
	}
	if len([]rune(secretText)) > 170 {
		_, _ = iq.Answer(b, []gotgbot.InlineQueryResult{
			gotgbot.InlineQueryResultArticle{
				Id:          "whisper_too_long",
				Title:       "⚠️ Whisper too long (max 170 characters)",
				Description: "Shorten your message so Telegram can display it in a popup.",
				InputMessageContent: gotgbot.InputTextMessageContent{
					MessageText: "🤫 Keep whispers under 170 characters!",
				},
			},
		}, &gotgbot.AnswerInlineQueryOpts{IsPersonal: true, CacheTime: &cacheOne})
		return ext.EndGroups
	}

	targetID := extraction.GetUserId(b, "@"+targetUname)
	displayTarget := "@" + targetUname
	fromName := playerDisplayName(&iq.From)
	w := defaultSocialGames.saveWhisperTarget(iq.From.Id, fromName, targetID, targetUname, displayTarget, secretText)

	kb := &gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{
				Text:         "👁️ Read Whisper",
				CallbackData: encodeCallbackData("game_wh", map[string]string{"id": w.id}),
			}},
		},
	}
	res := gotgbot.InlineQueryResultArticle{
		Id:          w.id,
		Title:       fmt.Sprintf("🤫 Send whisper to %s", displayTarget),
		Description: "Only " + displayTarget + " and you can read this secret",
		InputMessageContent: gotgbot.InputTextMessageContent{
			MessageText: fmt.Sprintf(
				"🤫 <b>Whisper</b> from <b>%s</b> → <b>%s</b>",
				html.EscapeString(fromName), html.EscapeString(displayTarget),
			),
			ParseMode: formatting.HTML,
		},
		ReplyMarkup: kb,
	}
	_, _ = iq.Answer(b, []gotgbot.InlineQueryResult{res}, &gotgbot.AnswerInlineQueryOpts{
		IsPersonal: true,
		CacheTime:  &cacheZero,
	})
	return ext.EndGroups
}

func init() {
	RegisterLegacyModule("GamesSocial", 285, LoadGamesSocial)
}
