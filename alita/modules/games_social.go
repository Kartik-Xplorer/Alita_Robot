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
	id         string
	chatID     int64
	messageID  int64
	p1         gamePlayer
	p2         gamePlayer // id == 0 means open challenge anyone can accept
	stake      int64
	p1Move     string
	p2Move     string
	expiryTmr  *time.Timer
}

// --- Word Chain ---

type wordChainGame struct {
	chatID    int64
	hostID    int64
	lastWord  string
	lastUser  int64
	count     int
	usedWords map[string]bool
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
	location  string
	votes     map[int64]int64 // voterID -> suspectID
	lobbyTmr  *time.Timer
}

var spyLocations = []string{
	"Submarine", "Coral Reef", "Lighthouse", "Harbour Cafe", "Cruise Ship",
	"Aquarium", "Pirate Cove", "Kelp Forest", "Fishing Pier", "Sea Lab",
	"Iceberg Station", "Cargo Freighter", "Sunken Temple", "Beach Resort",
	"Coast Guard Deck", "Pearl Market", "Deep Trench Pod", "Yacht Club",
}

type socialGamesManager struct {
	mu       sync.Mutex
	duels    map[string]*duelGame // key: duel ID
	chains   map[int64]*wordChainGame
	spies    map[int64]*spyGame
	randIntN func(int) int
}

func newSocialGamesManager() *socialGamesManager {
	return &socialGamesManager{
		duels:    make(map[string]*duelGame),
		chains:   make(map[int64]*wordChainGame),
		spies:    make(map[int64]*spyGame),
		randIntN: rand.IntN,
	}
}

var defaultSocialGames = newSocialGamesManager()

// LoadGamesSocial registers /duel, /chain, /spy, and their callbacks/watchers.
func LoadGamesSocial(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("duel", gamesSocialModule.cmdDuel))
	dispatcher.AddHandler(handlers.NewCommand("chain", gamesSocialModule.cmdChain))
	dispatcher.AddHandler(handlers.NewCommand("spy", gamesSocialModule.cmdSpy))

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_duel"), gamesSocialModule.cbDuel))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_spy"), gamesSocialModule.cbSpy))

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
	default:
		return move
	}
}

func resolveDuelWinner(m1, m2 string) int {
	if m1 == m2 {
		return 0
	}
	if (m1 == "cannon" && m2 == "net") ||
		(m1 == "net" && m2 == "shield") ||
		(m1 == "shield" && m2 == "cannon") {
		return 1
	}
	return 2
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
	return fmt.Sprintf(
		"⚔️ <b>SEA DUEL</b> · <i>%d pts</i>\n\n"+
			"%s <b>%s</b>  vs  %s %s\n\n"+
			"<i>Pick secretly: Cannon &gt; Net &gt; Shield &gt; Cannon</i>",
		d.stake, p1Status, html.EscapeString(d.p1.name), opp, p2Status,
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
		d.expiryTmr = time.AfterFunc(45*time.Second, func() {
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
	if move != "cannon" && move != "shield" && move != "net" {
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
		d.p1Move = move
	case d.p2.id == 0:
		d.p2 = gamePlayer{id: uid, name: uname}
		d.p2Move = move
	case uid == d.p2.id:
		d.p2Move = move
	default:
		defaultSocialGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This duel is between other sailors!"})
		return ext.EndGroups
	}

	if d.p1Move != "" && d.p2Move != "" {
		if d.expiryTmr != nil {
			d.expiryTmr.Stop()
		}
		delete(defaultSocialGames.duels, id)
		res := resolveDuelWinner(d.p1Move, d.p2Move)
		msgID := d.messageID
		chatID := d.chatID
		p1, p2 := d.p1, d.p2
		m1, m2 := d.p1Move, d.p2Move
		stake := d.stake
		defaultSocialGames.mu.Unlock()

		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "⚔️ Locked in!"})
		var outcome string
		switch res {
		case 1:
			crew.RecordDuelWin(chatID, p1.id, p1.name, "", stake)
			outcome = fmt.Sprintf("🏆 <b>%s</b> wins +%d Harbour Points!", html.EscapeString(p1.name), stake)
		case 2:
			crew.RecordDuelWin(chatID, p2.id, p2.name, "", stake)
			outcome = fmt.Sprintf("🏆 <b>%s</b> wins +%d Harbour Points!", html.EscapeString(p2.name), stake)
		default:
			outcome = "🤝 <b>Draw!</b> Both sailors chose the same move."
		}
		finalText := fmt.Sprintf(
			"⚔️ <b>SEA DUEL RESULT</b>\n\n%s: %s\n%s: %s\n\n%s",
			html.EscapeString(p1.name), duelMoveLabel(m1),
			html.EscapeString(p2.name), duelMoveLabel(m2),
			outcome,
		)
		editGameMessage(b, chatID, msgID, finalText, nil)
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
			"1 player is secretly the <b>Spy</b>; everyone else shares a secret harbour location.\n"+
			"<i>Make sure you've started the bot in PM so I can DM your secret role!</i>\n\n"+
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

func renderSpyVoting(g *spyGame, missingPM []string) (string, gotgbot.InlineKeyboardMarkup) {
	var rows [][]gotgbot.InlineKeyboardButton
	for _, p := range g.players {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{
				Text:         fmt.Sprintf("Vote: %s (%d)", p.name, countVotesFor(g.votes, p.id)),
				CallbackData: encodeCallbackData("game_spy", map[string]string{"a": "vote", "c": strconv.FormatInt(g.chatID, 10), "t": strconv.FormatInt(p.id, 10)}),
			},
		})
	}
	pmNote := ""
	if len(missingPM) > 0 {
		pmNote = fmt.Sprintf("\n\n⚠️ <i>Start the bot in PM to see your role: %s</i>", html.EscapeString(strings.Join(missingPM, ", ")))
	}
	text := fmt.Sprintf(
		"🕵️ <b>DEEP SEA SPY — Question &amp; Vote!</b>\n\n"+
			"Ask each other quick questions in chat, then tap a suspect below (%d/%d voted).%s",
		len(g.votes), len(g.players), pmNote,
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
		g.location = spyLocations[defaultSocialGames.randIntN(len(spyLocations))]
		players := append([]gamePlayer(nil), g.players...)
		loc := g.location
		spyID := g.spyID
		msgID := g.messageID
		defaultSocialGames.mu.Unlock()

		var missingPM []string
		for _, p := range players {
			dm := fmt.Sprintf("📍 <b>DEEP SEA SPY</b>\n\nLocation: <b>%s</b>\nFind the Spy among the crew!", html.EscapeString(loc))
			if p.id == spyID {
				dm = "🕵️ <b>DEEP SEA SPY</b>\n\nYou are the <b>SPY</b>! Blend in and don't get caught!"
			}
			if _, dmErr := b.SendMessage(p.id, dm, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML}); dmErr != nil {
				missingPM = append(missingPM, p.name)
			}
		}

		defaultSocialGames.mu.Lock()
		cur, ok := defaultSocialGames.spies[chatID]
		if !ok {
			defaultSocialGames.mu.Unlock()
			return ext.EndGroups
		}
		text, kb := renderSpyVoting(cur, missingPM)
		defaultSocialGames.mu.Unlock()

		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🕵️ Roles sent via PM!"})
		editGameMessage(b, chatID, msgID, text, &kb)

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
			loc := g.location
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
					"🎉 <b>CREW WINS!</b>\n\n🕵️ <b>%s</b> was caught as the Spy!\n📍 Location was: <b>%s</b> (+40 pts to crew)",
					html.EscapeString(spyPlayer.name), html.EscapeString(loc),
				), nil)
			} else {
				crew.RecordBonusPoints(chatID, spyPlayer.id, spyPlayer.name, "", 60, true)
				editGameMessage(b, chatID, msgID, fmt.Sprintf(
					"🦈 <b>THE SPY ESCAPED!</b>\n\nYou voted out <b>%s</b>, but <b>%s</b> was the Spy!\n📍 Location was: <b>%s</b> (+60 pts to Spy)",
					html.EscapeString(topSuspect.name), html.EscapeString(spyPlayer.name), html.EscapeString(loc),
				), nil)
			}
			return ext.EndGroups
		}

		text, kb := renderSpyVoting(g, nil)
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
		_, _ = msg.Reply(b, replyText, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	}
	return ext.ContinueGroups
}

func stopSocialGames(chatID, userID int64, isAdmin bool) bool {
	defaultSocialGames.mu.Lock()
	defer defaultSocialGames.mu.Unlock()
	stopped := false
	if c, ok := defaultSocialGames.chains[chatID]; ok && (isAdmin || c.hostID == userID) {
		delete(defaultSocialGames.chains, chatID)
		stopped = true
	}
	if s, ok := defaultSocialGames.spies[chatID]; ok && (isAdmin || s.hostID == userID) {
		if s.lobbyTmr != nil {
			s.lobbyTmr.Stop()
		}
		delete(defaultSocialGames.spies, chatID)
		stopped = true
	}
	return stopped
}

func init() {
	RegisterLegacyModule("GamesSocial", 285, LoadGamesSocial)
}
