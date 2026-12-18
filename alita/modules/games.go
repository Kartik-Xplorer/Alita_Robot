package modules

import (
	"bytes"
	"fmt"
	"html"
	"math/rand/v2"
	"slices"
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
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
)

var gamesModule = moduleStruct{
	moduleName:   "Games",
	handlerGroup: 23,
}

type gamePlayer struct {
	id   int64
	name string
}

// --- Letter Tide ---

type letterTidePhase int

const (
	ltLobby letterTidePhase = iota
	ltPlaying
)

type letterTideGame struct {
	chatID       int64
	hostID       int64
	messageID    int64
	phase        letterTidePhase
	players      []gamePlayer
	turnIdx      int
	round        int
	anchorLetter byte
	usedWords    map[string]bool
	lastWord     string
	longestWord  string
	timer        *time.Timer
	lobbyTimer   *time.Timer
}

func letterTideDifficulty(round int) (minLen int, turnSec int) {
	switch {
	case round <= 2:
		return 3, 25
	case round <= 4:
		return 4, 20
	case round <= 6:
		return 5, 15
	default:
		extra := (round - 7) / 2
		return 6 + extra, 12
	}
}

// --- SealWord ---

type sealWordMode int

const (
	swSolo sealWordMode = iota
	swAll
	swFew
)

type sealWordGuess struct {
	word  string
	tiles string
	marks string
	by    string
}

type sealWordGame struct {
	chatID    int64
	hostID    int64
	messageID int64
	mode      sealWordMode
	wordLen   int
	inLobby   bool
	allowed   map[int64]string
	target    string
	guesses   []sealWordGuess
	lobbyTmr  *time.Timer
}

// --- Fish Rush ---

type fishRushGame struct {
	id        string
	chatID    int64
	messageID int64
	ready     bool
	winnerID  int64
}

type gamesManager struct {
	mu          sync.Mutex
	letterTides map[int64]*letterTideGame
	sealWords   map[int64]*sealWordGame
	fishRushes  map[int64]*fishRushGame
	randIntN    func(int) int
}

func newGamesManager() *gamesManager {
	return &gamesManager{
		letterTides: make(map[int64]*letterTideGame),
		sealWords:   make(map[int64]*sealWordGame),
		fishRushes:  make(map[int64]*fishRushGame),
		randIntN:    rand.IntN,
	}
}

var defaultGames = newGamesManager()

// LoadGames registers /lettertide, /sealword, /fishrush, /endgame, and game callbacks.
func LoadGames(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("lettertide", gamesModule.cmdLetterTide))
	dispatcher.AddHandler(handlers.NewCommand("sealword", gamesModule.cmdSealWord))
	dispatcher.AddHandler(handlers.NewCommand("fishrush", gamesModule.cmdFishRush))
	dispatcher.AddHandler(handlers.NewCommand("endgame", gamesModule.cmdEndGame))

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_lt"), gamesModule.cbLetterTide))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_sw"), gamesModule.cbSealWord))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_fr"), gamesModule.cbFishRush))

	dispatcher.AddHandlerToGroup(handlers.NewMessage(message.Text, gamesModule.handleGameInput), gamesModule.handlerGroup)
	log.Info("[Modules] Games module loaded")
}

func playerDisplayName(u *gotgbot.User) string {
	if u == nil {
		return "Sailor"
	}
	if u.Username != "" {
		return "@" + u.Username
	}
	if u.FirstName != "" {
		return u.FirstName
	}
	return fmt.Sprintf("User %d", u.Id)
}

func isGroupChat(chat *gotgbot.Chat) bool {
	return chat != nil && (chat.Type == "group" || chat.Type == "supergroup")
}

func editGameMessage(b *gotgbot.Bot, chatID, msgID int64, text string, kb *gotgbot.InlineKeyboardMarkup) {
	if b == nil || msgID == 0 {
		return
	}
	opts := &gotgbot.EditMessageTextOpts{
		ChatId:    chatID,
		MessageId: msgID,
		Text:      text,
		ParseMode: formatting.HTML,
	}
	if kb != nil {
		opts.ReplyMarkup = *kb
	}
	_, _, _ = b.EditMessageText(opts)
}

// ---------- Letter Tide ----------

func renderLetterTideLobby(g *letterTideGame) (string, gotgbot.InlineKeyboardMarkup) {
	var names []string
	for i, p := range g.players {
		names = append(names, fmt.Sprintf("%d. %s", i+1, html.EscapeString(p.name)))
	}
	text := fmt.Sprintf(
		"🌊 <b>LETTER TIDE — Lobby</b>\n\n"+
			"The first player writes <b>any word</b> — its starting letter becomes the battle letter for everyone!\n"+
			"Each round gets harder (longer words, shorter timer).\n\n"+
			"<b>Crew joined (%d):</b>\n%s\n\n"+
			"<i>Tap Join Battle below! Starts automatically in 25s (min 2 players).</i>",
		len(g.players), strings.Join(names, "\n"),
	)
	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{
					Text:         "🦭 Join Battle",
					CallbackData: encodeCallbackData("game_lt", map[string]string{"a": "join", "c": strconv.FormatInt(g.chatID, 10)}),
				},
				{
					Text:         "⚓ Start Now",
					CallbackData: encodeCallbackData("game_lt", map[string]string{"a": "start", "c": strconv.FormatInt(g.chatID, 10)}),
				},
			},
		},
	}
	return text, kb
}

func renderLetterTideBoard(g *letterTideGame, notice string) string {
	minLen, turnSec := letterTideDifficulty(g.round)
	current := g.players[g.turnIdx]

	var letterInfo string
	if g.anchorLetter == 0 {
		letterInfo = "<b>Anchor letter:</b> <i>Waiting for first word...</i>"
	} else {
		letterInfo = fmt.Sprintf("<b>Anchor letter:</b> <code>%s</code>", strings.ToUpper(string(g.anchorLetter)))
	}

	var crew []string
	for i, p := range g.players {
		marker := "•"
		if i == g.turnIdx {
			marker = "👉"
		}
		crew = append(crew, fmt.Sprintf("%s %s", marker, html.EscapeString(p.name)))
	}

	lastInfo := ""
	if g.lastWord != "" {
		lastInfo = fmt.Sprintf("\n<b>Last word:</b> <code>%s</code>", html.EscapeString(g.lastWord))
	}
	noticeBlock := ""
	if notice != "" {
		noticeBlock = "\n\n" + notice
	}

	return fmt.Sprintf(
		"🌊 <b>LETTER TIDE — Round %d</b>\n\n"+
			"%s\n"+
			"<b>Min length:</b> %d letters · <b>Timer:</b> %ds%s\n\n"+
			"<b>Turn:</b> <a href=\"tg://user?id=%d\">%s</a>\n"+
			"<b>Alive (%d):</b>\n%s%s",
		g.round, letterInfo, minLen, turnSec, lastInfo,
		current.id, html.EscapeString(current.name),
		len(g.players), strings.Join(crew, "\n"), noticeBlock,
	)
}

func (moduleStruct) cmdLetterTide(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🌊 Letter Tide can only be played in groups!", nil)
		return ext.EndGroups
	}

	defaultGames.mu.Lock()
	if _, exists := defaultGames.letterTides[chat.Id]; exists {
		defaultGames.mu.Unlock()
		_, _ = msg.Reply(b, "🌊 A Letter Tide battle is already active in this harbour! Use /endgame to stop it.", nil)
		return ext.EndGroups
	}

	g := &letterTideGame{
		chatID:    chat.Id,
		hostID:    user.Id,
		phase:     ltLobby,
		players:   []gamePlayer{{id: user.Id, name: playerDisplayName(user)}},
		round:     1,
		usedWords: make(map[string]bool),
	}
	text, kb := renderLetterTideLobby(g)
	defaultGames.letterTides[chat.Id] = g
	defaultGames.mu.Unlock()

	sent, err := msg.Reply(b, text, &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	if err != nil {
		defaultGames.mu.Lock()
		delete(defaultGames.letterTides, chat.Id)
		defaultGames.mu.Unlock()
		return ext.EndGroups
	}

	defaultGames.mu.Lock()
	if cur, ok := defaultGames.letterTides[chat.Id]; ok && cur == g {
		g.messageID = sent.MessageId
		g.lobbyTimer = time.AfterFunc(25*time.Second, func() {
			defaultGames.startLetterTideLobby(b, chat.Id)
		})
	}
	defaultGames.mu.Unlock()
	return ext.EndGroups
}

func (m *gamesManager) startLetterTideLobby(b *gotgbot.Bot, chatID int64) {
	m.mu.Lock()
	g, ok := m.letterTides[chatID]
	if !ok || g.phase != ltLobby {
		m.mu.Unlock()
		return
	}
	if g.lobbyTimer != nil {
		g.lobbyTimer.Stop()
	}
	if len(g.players) < 2 {
		delete(m.letterTides, chatID)
		msgID := g.messageID
		m.mu.Unlock()
		if b != nil && msgID != 0 {
			editGameMessage(b, chatID, msgID, "🌊 <b>LETTER TIDE</b> cancelled — need at least 2 players to set sail.", nil)
		}
		return
	}

	g.phase = ltPlaying
	g.turnIdx = 0
	g.round = 1
	text := renderLetterTideBoard(g, "⚓ <i>Player 1: type any valid word to set the battle letter!</i>")
	msgID := g.messageID
	m.scheduleLetterTideTurnTimeoutLocked(b, g)
	m.mu.Unlock()

	if b != nil && msgID != 0 {
		editGameMessage(b, chatID, msgID, text, nil)
	}
}

func (m *gamesManager) scheduleLetterTideTurnTimeoutLocked(b *gotgbot.Bot, g *letterTideGame) {
	if g.timer != nil {
		g.timer.Stop()
	}
	_, turnSec := letterTideDifficulty(g.round)
	expectedRound := g.round
	expectedTurn := g.turnIdx
	chatID := g.chatID
	g.timer = time.AfterFunc(time.Duration(turnSec)*time.Second, func() {
		m.handleLetterTideTimeout(b, chatID, expectedRound, expectedTurn)
	})
}

func (m *gamesManager) handleLetterTideTimeout(b *gotgbot.Bot, chatID int64, round, turnIdx int) {
	m.mu.Lock()
	g, ok := m.letterTides[chatID]
	if !ok || g.phase != ltPlaying || g.round != round || g.turnIdx != turnIdx {
		m.mu.Unlock()
		return
	}
	eliminated := g.players[g.turnIdx]
	g.players = append(g.players[:g.turnIdx], g.players[g.turnIdx+1:]...)

	if len(g.players) == 1 {
		winner := g.players[0]
		longest := g.longestWord
		delete(m.letterTides, chatID)
		m.mu.Unlock()
		crew.RecordGameWin(chatID, winner.id, winner.name, "", "lettertide", longest)
		if b != nil {
			_, _ = b.SendMessage(chatID, fmt.Sprintf(
				"🏆 <b>LETTER TIDE CHAMPION!</b>\n\n⏰ %s ran out of time!\n🦭 <b>%s</b> is the last sailor standing (survived %d rounds)!",
				html.EscapeString(eliminated.name), html.EscapeString(winner.name), g.round,
			), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		}
		return
	}

	if g.turnIdx >= len(g.players) {
		g.turnIdx = 0
		g.round++
	}
	notice := fmt.Sprintf("⏰ <b>%s</b> timed out and fell overboard!", html.EscapeString(eliminated.name))
	text := renderLetterTideBoard(g, notice)
	msgID := g.messageID
	m.scheduleLetterTideTurnTimeoutLocked(b, g)
	m.mu.Unlock()

	if b != nil && msgID != 0 {
		editGameMessage(b, chatID, msgID, text, nil)
	}
}

func (m *gamesManager) processLetterTideWord(chatID, userID int64, rawWord string) (handled bool, editText string, winMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	g, ok := m.letterTides[chatID]
	if !ok || g.phase != ltPlaying {
		return false, "", ""
	}
	if g.players[g.turnIdx].id != userID {
		return false, "", ""
	}

	word := strings.ToLower(strings.TrimSpace(rawWord))
	// Ignore multi-word chat chatter; only evaluate single-word attempts.
	if word == "" || strings.ContainsAny(word, " \t\n") || strings.HasPrefix(word, "/") {
		return false, "", ""
	}

	minLen, _ := letterTideDifficulty(g.round)
	var failReason string
	if !isValidEnglishWord(word) {
		failReason = fmt.Sprintf("<code>%s</code> is not in my ocean dictionary", html.EscapeString(word))
	} else if len(word) < minLen {
		failReason = fmt.Sprintf("<code>%s</code> is too short (need %d+ letters)", html.EscapeString(word), minLen)
	} else if g.anchorLetter != 0 && word[0] != g.anchorLetter {
		failReason = fmt.Sprintf("<code>%s</code> does not start with <code>%s</code>", html.EscapeString(word), strings.ToUpper(string(g.anchorLetter)))
	} else if g.usedWords[word] {
		failReason = fmt.Sprintf("<code>%s</code> was already used", html.EscapeString(word))
	}

	if failReason != "" {
		eliminated := g.players[g.turnIdx]
		g.players = append(g.players[:g.turnIdx], g.players[g.turnIdx+1:]...)
		if len(g.players) == 1 {
			if g.timer != nil {
				g.timer.Stop()
			}
			winner := g.players[0]
			longest := g.longestWord
			delete(m.letterTides, chatID)
			crew.RecordGameWin(chatID, winner.id, winner.name, "", "lettertide", longest)
			return true, "", fmt.Sprintf(
				"🏆 <b>LETTER TIDE CHAMPION!</b>\n\n💥 %s (%s) sank!\n🦭 <b>%s</b> wins the battle after %d rounds!",
				html.EscapeString(eliminated.name), failReason, html.EscapeString(winner.name), g.round,
			)
		}
		if g.turnIdx >= len(g.players) {
			g.turnIdx = 0
			g.round++
		}
		notice := fmt.Sprintf("💦 <b>%s</b> knocked overboard (%s)!", html.EscapeString(eliminated.name), failReason)
		return true, renderLetterTideBoard(g, notice), ""
	}

	// Valid word!
	if g.anchorLetter == 0 {
		g.anchorLetter = word[0]
	}
	g.usedWords[word] = true
	g.lastWord = word
	if len(word) > len(g.longestWord) {
		g.longestWord = word
	}
	g.turnIdx++
	if g.turnIdx >= len(g.players) {
		g.turnIdx = 0
		g.round++
	}
	return true, renderLetterTideBoard(g, ""), ""
}

func (moduleStruct) cbLetterTide(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_lt")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	action, _ := decoded.Field("a")
	chatStr, _ := decoded.Field("c")
	chatID, err := strconv.ParseInt(chatStr, 10, 64)
	if err != nil {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultGames.mu.Lock()
	g, exists := defaultGames.letterTides[chatID]
	if !exists || g.phase != ltLobby {
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This lobby is no longer active."})
		return ext.EndGroups
	}

	switch action {
	case "join":
		already := false
		for _, p := range g.players {
			if p.id == query.From.Id {
				already = true
				break
			}
		}
		if already {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "You're already in the crew!"})
			return ext.EndGroups
		}
		g.players = append(g.players, gamePlayer{id: query.From.Id, name: playerDisplayName(&query.From)})
		text, kb := renderLetterTideLobby(g)
		msgID := g.messageID
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🦭 Welcome aboard!"})
		editGameMessage(b, chatID, msgID, text, &kb)
	case "start":
		if query.From.Id != g.hostID {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only the host can start early!"})
			return ext.EndGroups
		}
		if len(g.players) < 2 {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Need at least 2 players to start!"})
			return ext.EndGroups
		}
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "⚓ Starting battle!"})
		defaultGames.startLetterTideLobby(b, chatID)
	default:
		defaultGames.mu.Unlock()
	}
	return ext.EndGroups
}

// ---------- SealWord ----------

func evaluateSealWordMarks(guess, target string) string {
	g := []rune(strings.ToLower(guess))
	t := []rune(strings.ToLower(target))
	n := len(t)
	if len(g) != n || n == 0 {
		return ""
	}
	res := make([]byte, n)
	remaining := make(map[rune]int)

	for i := 0; i < n; i++ {
		if g[i] == t[i] {
			res[i] = 'G'
		} else {
			remaining[t[i]]++
		}
	}
	for i := 0; i < n; i++ {
		if res[i] != 0 {
			continue
		}
		if remaining[g[i]] > 0 {
			res[i] = 'Y'
			remaining[g[i]]--
		} else {
			res[i] = 'B'
		}
	}
	return string(res)
}

func evaluateSealWordGuess(guess, target string) string {
	marks := evaluateSealWordMarks(guess, target)
	var sb strings.Builder
	for _, m := range marks {
		switch m {
		case 'G':
			sb.WriteString("🟩")
		case 'Y':
			sb.WriteString("🟨")
		default:
			sb.WriteString("⬛")
		}
	}
	return sb.String()
}

func isNAlphaASCII(word string, n int) bool {
	if len(word) != n {
		return false
	}
	for i := 0; i < n; i++ {
		if word[i] < 'a' || word[i] > 'z' {
			return false
		}
	}
	return true
}

func parseSealWordLenArg(arg string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(arg))
	s = strings.TrimSuffix(s, "-letter")
	s = strings.TrimSuffix(s, "letter")
	s = strings.TrimSuffix(s, "l")
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

func summarizeSealWordTiles(tiles string) (exact, wrongSpot, miss int) {
	exact = strings.Count(tiles, "🟩")
	wrongSpot = strings.Count(tiles, "🟨")
	miss = strings.Count(tiles, "⬛")
	return exact, wrongSpot, miss
}

func renderSealWordBoardKeyboard(chatID int64) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🏳️ Give Up (Reveal Word)", CallbackData: encodeCallbackData("game_sw", map[string]string{"a": "giveup", "c": strconv.FormatInt(chatID, 10)})},
			},
		},
	}
}

func renderSealWordBoard(g *sealWordGame, solved bool) string {
	modeLabel := "Solo"
	switch g.mode {
	case swAll:
		modeLabel = "All Crew"
	case swFew:
		var names []string
		for _, n := range g.allowed {
			names = append(names, html.EscapeString(n))
		}
		slices.Sort(names)
		modeLabel = "Crew (" + strings.Join(names, ", ") + ")"
	}

	const maxVisibleRows = 12
	var rows []string
	startIdx := 0
	if len(g.guesses) > maxVisibleRows {
		startIdx = len(g.guesses) - maxVisibleRows
		rows = append(rows, fmt.Sprintf("<i>… %d earlier guesses</i>", startIdx))
	}
	for i := startIdx; i < len(g.guesses); i++ {
		gs := g.guesses[i]
		rows = append(rows, fmt.Sprintf("%s  <code>%s</code> <i>(%s)</i>", gs.tiles, strings.ToUpper(gs.word), html.EscapeString(gs.by)))
	}
	if len(g.guesses) == 0 {
		rows = append(rows, "⬜⬜⬜⬜⬜")
	}

	var footer string
	switch {
	case solved && len(g.guesses) > 0:
		last := g.guesses[len(g.guesses)-1]
		guessWord := "guesses"
		if len(g.guesses) == 1 {
			guessWord = "guess"
		}
		footer = fmt.Sprintf(
			"🎉 <b>CORRECT!</b> <code>%s</code> cracked in <b>%d %s</b> by <b>%s</b>!",
			strings.ToUpper(g.target), len(g.guesses), guessWord, html.EscapeString(last.by),
		)
	case len(g.guesses) > 0:
		last := g.guesses[len(g.guesses)-1]
		exact, wrongSpot, miss := summarizeSealWordTiles(last.tiles)
		footer = fmt.Sprintf(
			"<b>Last word:</b> <code>%s</code> — <b>%d</b> right spot (🟩) · <b>%d</b> wrong spot (🟨) · <b>%d</b> miss (⬛)\n"+
				"<i>Type another 5-letter English word to keep guessing! (Guesses: %d)</i>",
			strings.ToUpper(last.word), exact, wrongSpot, miss, len(g.guesses),
		)
	default:
		footer = "<i>Type any 5-letter English word to guess! (🟩 right spot · 🟨 wrong spot · ⬛ miss)</i>"
	}

	return fmt.Sprintf(
		"🦭 <b>SEALWORD</b> · <i>%s</i>\n\n%s\n\n%s",
		modeLabel, strings.Join(rows, "\n"), footer,
	)
}

func renderSealWordLobby(g *sealWordGame) (string, gotgbot.InlineKeyboardMarkup) {
	var names []string
	for _, n := range g.allowed {
		names = append(names, "• "+html.EscapeString(n))
	}
	slices.Sort(names)
	text := fmt.Sprintf(
		"🦭 <b>SEALWORD — %d-Letter Lobby</b>\n\n<b>Players (%d/4):</b>\n%s\n\n<i>Tap Join below! Host can tap Start anytime.</i>",
		g.wordLen, len(g.allowed), strings.Join(names, "\n"),
	)
	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🦭 Join (max 4)", CallbackData: encodeCallbackData("game_sw", map[string]string{"a": "join", "c": strconv.FormatInt(g.chatID, 10)})},
				{Text: "⚓ Start", CallbackData: encodeCallbackData("game_sw", map[string]string{"a": "start", "c": strconv.FormatInt(g.chatID, 10)})},
			},
		},
	}
	return text, kb
}

func (moduleStruct) cmdSealWord(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🦭 SealWord is designed for group chats!", nil)
		return ext.EndGroups
	}

	defaultGames.mu.Lock()
	if _, exists := defaultGames.sealWords[chat.Id]; exists {
		defaultGames.mu.Unlock()
		_, _ = msg.Reply(b, "🦭 A SealWord game is already running here! Use /endgame to stop it.", nil)
		return ext.EndGroups
	}
	defaultGames.mu.Unlock()

	mode := swSolo
	wordLen := 5
	inLobby := false
	allowed := map[int64]string{user.Id: playerDisplayName(user)}

	args := ctx.Args()[1:]
	for _, arg := range args {
		low := strings.ToLower(arg)
		switch low {
		case "all":
			mode = swAll
			continue
		case "join":
			mode = swFew
			inLobby = true
			continue
		case "solo":
			mode = swSolo
			continue
		}
		if strings.HasPrefix(arg, "@") {
			if uid := extraction.GetUserId(b, arg); uid != 0 && uid != b.Id {
				mode = swFew
				allowed[uid] = arg
			}
			continue
		}
		if n, ok := parseSealWordLenArg(low); ok {
			if n < 4 || n > 7 {
				_, _ = msg.Reply(b, "🦭 Supported SealWord letter modes are <b>4</b>, <b>5</b>, <b>6</b>, or <b>7</b> letters.\nExample: <code>/sealword 4</code> or <code>/sealword 6 all</code>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
				return ext.EndGroups
			}
			wordLen = n
		}
	}

	// Support /sealword @user1 @user2 (or replying to someone) for few-players mode.
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && !msg.ReplyToMessage.From.IsBot {
		mode = swFew
		allowed[msg.ReplyToMessage.From.Id] = playerDisplayName(msg.ReplyToMessage.From)
	}
	for _, ent := range msg.Entities {
		if ent.Type == "text_mention" && ent.User != nil && !ent.User.IsBot {
			mode = swFew
			allowed[ent.User.Id] = playerDisplayName(ent.User)
		}
	}

	target := pickSealWordTarget(wordLen, defaultGames.randIntN)
	g := &sealWordGame{
		chatID:  chat.Id,
		hostID:  user.Id,
		mode:    mode,
		wordLen: wordLen,
		inLobby: inLobby,
		allowed: allowed,
		target:  target,
	}

	defaultGames.mu.Lock()
	if _, exists := defaultGames.sealWords[chat.Id]; exists {
		defaultGames.mu.Unlock()
		_, _ = msg.Reply(b, "🦭 A SealWord game is already running here! Use /endgame to stop it.", nil)
		return ext.EndGroups
	}
	defaultGames.sealWords[chat.Id] = g
	defaultGames.mu.Unlock()

	if inLobby {
		text, kb := renderSealWordLobby(g)
		sent, err := msg.Reply(b, text, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML, ReplyMarkup: kb})
		if err != nil {
			defaultGames.mu.Lock()
			delete(defaultGames.sealWords, chat.Id)
			defaultGames.mu.Unlock()
			return ext.EndGroups
		}
		defaultGames.mu.Lock()
		g.messageID = sent.MessageId
		defaultGames.mu.Unlock()
		return ext.EndGroups
	}

	kb := renderSealWordBoardKeyboard(chat.Id)
	caption := fmt.Sprintf("🦭 <b>%d-letter mode</b> — type any %d-letter English word to guess!", wordLen, wordLen)
	var sent *gotgbot.Message
	var err error
	if pngBytes, pngErr := renderSealWordBoardPNG(g, false, ""); pngErr == nil {
		sent, err = b.SendPhoto(chat.Id, gotgbot.InputFileByReader("sealword.png", bytes.NewReader(pngBytes)), &gotgbot.SendPhotoOpts{
			Caption:         caption,
			ParseMode:       formatting.HTML,
			ReplyParameters: &gotgbot.ReplyParameters{MessageId: msg.MessageId},
			ReplyMarkup:     kb,
		})
	} else {
		sent, err = msg.Reply(b, renderSealWordBoard(g, false), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML, ReplyMarkup: kb})
	}
	if err != nil {
		defaultGames.mu.Lock()
		delete(defaultGames.sealWords, chat.Id)
		defaultGames.mu.Unlock()
		return ext.EndGroups
	}
	defaultGames.mu.Lock()
	g.messageID = sent.MessageId
	defaultGames.mu.Unlock()
	return ext.EndGroups
}

type sealWordInputResult struct {
	accepted     bool
	solved       bool
	prevMsgID    int64
	rejectReason string
	boardText    string
	boardPNG     []byte
	caption      string
	doneMsg      string
}

func (m *gamesManager) processSealWordInput(chatID, userID int64, userName, rawGuess string) sealWordInputResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	g, ok := m.sealWords[chatID]
	if !ok || g.inLobby {
		return sealWordInputResult{}
	}
	if g.mode != swAll {
		if _, allowed := g.allowed[userID]; !allowed {
			return sealWordInputResult{}
		}
	}
	wordLen := g.wordLen
	if wordLen < 4 || wordLen > 7 {
		wordLen = len(g.target)
		if wordLen < 4 {
			wordLen = 5
		}
		g.wordLen = wordLen
	}

	word := strings.ToLower(strings.TrimSpace(rawGuess))
	if !isNAlphaASCII(word, wordLen) {
		return sealWordInputResult{}
	}

	for _, prev := range g.guesses {
		if prev.word == word {
			return sealWordInputResult{
				rejectReason: fmt.Sprintf("🦭 <code>%s</code> was already guessed! Try a new %d-letter word.", strings.ToUpper(word), wordLen),
			}
		}
	}
	if !isValidEnglishWord(word) {
		return sealWordInputResult{
			rejectReason: fmt.Sprintf("🦭 <code>%s</code> isn't in my English word list — try another %d-letter word!", strings.ToUpper(word), wordLen),
		}
	}

	marks := evaluateSealWordMarks(word, g.target)
	tiles := evaluateSealWordGuess(word, g.target)
	g.guesses = append(g.guesses, sealWordGuess{word: word, tiles: tiles, marks: marks, by: userName})
	prevMsgID := g.messageID

	if word == g.target {
		board := renderSealWordBoard(g, true)
		pngBytes, _ := renderSealWordBoardPNG(g, true, g.target)
		delete(m.sealWords, chatID)
		crew.RecordGameWin(chatID, userID, userName, "", "sealword", g.target)
		guessWord := "guesses"
		if len(g.guesses) == 1 {
			guessWord = "guess"
		}
		done := fmt.Sprintf(
			"🎉 <b>SEALWORD SOLVED!</b>\n\n🦭 <b>%s</b> cracked <code>%s</code> in <b>%d %s</b>!",
			html.EscapeString(userName), strings.ToUpper(g.target), len(g.guesses), guessWord,
		)
		return sealWordInputResult{
			accepted:  true,
			solved:    true,
			prevMsgID: prevMsgID,
			boardText: board,
			boardPNG:  pngBytes,
			caption:   done,
			doneMsg:   done,
		}
	}
	pngBytes, _ := renderSealWordBoardPNG(g, false, "")
	exact, wrongSpot, miss := summarizeSealWordTiles(tiles)
	caption := fmt.Sprintf(
		"<code>%s</code> — <b>%d</b> exact · <b>%d</b> wrong spot · <b>%d</b> miss <i>(Guesses: %d)</i>",
		strings.ToUpper(word), exact, wrongSpot, miss, len(g.guesses),
	)
	return sealWordInputResult{
		accepted:  true,
		prevMsgID: prevMsgID,
		boardText: renderSealWordBoard(g, false),
		boardPNG:  pngBytes,
		caption:   caption,
	}
}

func (m *gamesManager) processSealWordGuess(chatID, userID int64, userName, rawGuess string) (handled bool, editText string, doneMsg string) {
	res := m.processSealWordInput(chatID, userID, userName, rawGuess)
	return res.accepted, res.boardText, res.doneMsg
}

func (m *gamesManager) giveUpSealWord(chatID int64) (boardText string, pngBytes []byte, msgID int64, targetWord string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, exists := m.sealWords[chatID]
	if !exists {
		return "", nil, 0, "", false
	}
	msgID = g.messageID
	guessWord := "guesses"
	if len(g.guesses) == 1 {
		guessWord = "guess"
	}
	rowsText := ""
	if len(g.guesses) > 0 {
		var rows []string
		startIdx := 0
		if len(g.guesses) > 12 {
			startIdx = len(g.guesses) - 12
		}
		for i := startIdx; i < len(g.guesses); i++ {
			gs := g.guesses[i]
			rows = append(rows, fmt.Sprintf("%s  <code>%s</code> <i>(%s)</i>", gs.tiles, strings.ToUpper(gs.word), html.EscapeString(gs.by)))
		}
		rowsText = "\n\n" + strings.Join(rows, "\n")
	}
	targetUpper := strings.ToUpper(g.target)
	nGuesses := len(g.guesses)
	pngBytes, _ = renderSealWordBoardPNG(g, false, g.target)
	delete(m.sealWords, chatID)
	return fmt.Sprintf(
		"🏳️ <b>SEALWORD ENDED</b>%s\n\nThe correct word was: <code>%s</code> (after %d %s).",
		rowsText, targetUpper, nGuesses, guessWord,
	), pngBytes, msgID, targetUpper, true
}

func (moduleStruct) cbSealWord(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_sw")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	action, _ := decoded.Field("a")
	chatStr, _ := decoded.Field("c")
	chatID, err := strconv.ParseInt(chatStr, 10, 64)
	if err != nil {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultGames.mu.Lock()
	g, exists := defaultGames.sealWords[chatID]
	if !exists {
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This SealWord game is already finished."})
		return ext.EndGroups
	}

	if action == "giveup" {
		if query.From.Id != g.hostID && !chat_status.IsUserAdmin(b, chatID, query.From.Id) {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only the host or an admin can reveal the word!"})
			return ext.EndGroups
		}
		defaultGames.mu.Unlock()
		if endText, pngBytes, msgID, targetUpper, ended := defaultGames.giveUpSealWord(chatID); ended {
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🏳️ Word revealed!"})
			if len(pngBytes) > 0 {
				if sent, err := b.SendPhoto(chatID, gotgbot.InputFileByReader("sealword.png", bytes.NewReader(pngBytes)), &gotgbot.SendPhotoOpts{
					Caption:   fmt.Sprintf("🏳️ <b>SEALWORD ENDED</b> — The correct word was <code>%s</code>.", targetUpper),
					ParseMode: formatting.HTML,
				}); err == nil && sent != nil {
					if msgID != 0 {
						_, _ = b.DeleteMessage(chatID, msgID, nil)
					}
					return ext.EndGroups
				}
			}
			editGameMessage(b, chatID, msgID, endText, nil)
		}
		return ext.EndGroups
	}

	if !g.inLobby {
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This SealWord lobby is closed."})
		return ext.EndGroups
	}

	switch action {
	case "join":
		if _, already := g.allowed[query.From.Id]; already {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "You're already in!"})
			return ext.EndGroups
		}
		if len(g.allowed) >= 4 {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Lobby is full (max 4)!"})
			return ext.EndGroups
		}
		g.allowed[query.From.Id] = playerDisplayName(&query.From)
		text, kb := renderSealWordLobby(g)
		msgID := g.messageID
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🦭 Joined SealWord!"})
		editGameMessage(b, chatID, msgID, text, &kb)
	case "start":
		if query.From.Id != g.hostID {
			defaultGames.mu.Unlock()
			_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Only the host can start!"})
			return ext.EndGroups
		}
		g.inLobby = false
		wordLen := g.wordLen
		if wordLen < 4 || wordLen > 7 {
			wordLen = 5
		}
		board := renderSealWordBoard(g, false)
		boardKb := renderSealWordBoardKeyboard(chatID)
		pngBytes, _ := renderSealWordBoardPNG(g, false, "")
		msgID := g.messageID
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🦭 SealWord started!"})
		if len(pngBytes) > 0 {
			if sent, err := b.SendPhoto(chatID, gotgbot.InputFileByReader("sealword.png", bytes.NewReader(pngBytes)), &gotgbot.SendPhotoOpts{
				Caption:     fmt.Sprintf("🦭 <b>%d-letter mode</b> — type any %d-letter English word to guess!", wordLen, wordLen),
				ParseMode:   formatting.HTML,
				ReplyMarkup: boardKb,
			}); err == nil && sent != nil {
				defaultGames.mu.Lock()
				if cur, ok := defaultGames.sealWords[chatID]; ok {
					cur.messageID = sent.MessageId
				}
				defaultGames.mu.Unlock()
				if msgID != 0 {
					_, _ = b.DeleteMessage(chatID, msgID, nil)
				}
				return ext.EndGroups
			}
		}
		editGameMessage(b, chatID, msgID, board, &boardKb)
	default:
		defaultGames.mu.Unlock()
	}
	return ext.EndGroups
}

// ---------- Catch the Fish ----------

func (moduleStruct) cmdFishRush(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil {
		return ext.EndGroups
	}
	msg, chat := ctx.EffectiveMessage, ctx.EffectiveChat
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🐟 Fish Rush can only be played in groups!", nil)
		return ext.EndGroups
	}

	defaultGames.mu.Lock()
	if _, exists := defaultGames.fishRushes[chat.Id]; exists {
		defaultGames.mu.Unlock()
		_, _ = msg.Reply(b, "🐟 A Fish Rush round is already active here!", nil)
		return ext.EndGroups
	}
	g := &fishRushGame{
		id:     strconv.FormatInt(time.Now().UnixNano(), 36),
		chatID: chat.Id,
	}
	defaultGames.fishRushes[chat.Id] = g
	defaultGames.mu.Unlock()

	sent, err := msg.Reply(b, "🌊 <b>Watch the surface...</b>\n<i>Get ready to catch the fish!</i>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	if err != nil {
		defaultGames.mu.Lock()
		delete(defaultGames.fishRushes, chat.Id)
		defaultGames.mu.Unlock()
		return ext.EndGroups
	}

	defaultGames.mu.Lock()
	g.messageID = sent.MessageId
	wait := time.Duration(2+defaultGames.randIntN(4)) * time.Second
	defaultGames.mu.Unlock()

	time.AfterFunc(wait, func() {
		defaultGames.mu.Lock()
		cur, ok := defaultGames.fishRushes[chat.Id]
		if !ok || cur != g {
			defaultGames.mu.Unlock()
			return
		}
		cur.ready = true
		defaultGames.mu.Unlock()

		kb := gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
				{{Text: "🐟 CATCH!", CallbackData: encodeCallbackData("game_fr", map[string]string{"c": strconv.FormatInt(chat.Id, 10), "id": g.id})}},
			},
		}
		editGameMessage(b, chat.Id, g.messageID, "🐟 <b>A GOLDEN FISH SURFACED!</b>\n\nTap the button first!", &kb)
	})

	return ext.EndGroups
}

func (moduleStruct) cbFishRush(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_fr")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	chatStr, _ := decoded.Field("c")
	id, _ := decoded.Field("id")
	chatID, err := strconv.ParseInt(chatStr, 10, 64)
	if err != nil {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultGames.mu.Lock()
	g, exists := defaultGames.fishRushes[chatID]
	if !exists || g.id != id || !g.ready || g.winnerID != 0 {
		defaultGames.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Too late — the fish swam away!"})
		return ext.EndGroups
	}
	g.winnerID = query.From.Id
	msgID := g.messageID
	delete(defaultGames.fishRushes, chatID)
	defaultGames.mu.Unlock()

	winner := playerDisplayName(&query.From)
	crew.RecordGameWin(chatID, query.From.Id, winner, query.From.Username, "fishrush", "")
	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🐟 Caught it!"})
	editGameMessage(b, chatID, msgID, fmt.Sprintf("🏆 <b>%s</b> caught the fish first! Quickest flippers in the harbour.", html.EscapeString(winner)), nil)
	return ext.EndGroups
}

// ---------- Shared Input & /endgame ----------

func (moduleStruct) handleGameInput(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.ContinueGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if user.IsBot || !isGroupChat(chat) || strings.TrimSpace(msg.Text) == "" {
		return ext.ContinueGroups
	}

	if handled, editText, winMsg := defaultGames.processLetterTideWord(chat.Id, user.Id, msg.Text); handled {
		defaultGames.mu.Lock()
		var msgID int64
		if g, ok := defaultGames.letterTides[chat.Id]; ok {
			msgID = g.messageID
			defaultGames.scheduleLetterTideTurnTimeoutLocked(b, g)
		}
		defaultGames.mu.Unlock()
		if editText != "" && msgID != 0 {
			editGameMessage(b, chat.Id, msgID, editText, nil)
		}
		if winMsg != "" {
			_, _ = b.SendMessage(chat.Id, winMsg, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		}
		return ext.ContinueGroups
	}

	res := defaultGames.processSealWordInput(chat.Id, user.Id, playerDisplayName(user), msg.Text)
	if res.rejectReason != "" {
		_, _ = msg.Reply(b, res.rejectReason, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.ContinueGroups
	}
	if !res.accepted {
		return ext.ContinueGroups
	}

	var sent *gotgbot.Message
	var err error
	if len(res.boardPNG) > 0 {
		photoOpts := &gotgbot.SendPhotoOpts{
			Caption:         res.caption,
			ParseMode:       formatting.HTML,
			ReplyParameters: &gotgbot.ReplyParameters{MessageId: msg.MessageId},
		}
		if !res.solved {
			photoOpts.ReplyMarkup = renderSealWordBoardKeyboard(chat.Id)
		}
		sent, err = b.SendPhoto(chat.Id, gotgbot.InputFileByReader("sealword.png", bytes.NewReader(res.boardPNG)), photoOpts)
	} else {
		var opts *gotgbot.SendMessageOpts
		if res.solved {
			opts = &gotgbot.SendMessageOpts{ParseMode: formatting.HTML}
		} else {
			opts = &gotgbot.SendMessageOpts{
				ParseMode:   formatting.HTML,
				ReplyMarkup: renderSealWordBoardKeyboard(chat.Id),
			}
		}
		sent, err = msg.Reply(b, res.boardText, opts)
	}

	if err == nil && sent != nil {
		prevID := res.prevMsgID
		if !res.solved {
			defaultGames.mu.Lock()
			if sw, ok := defaultGames.sealWords[chat.Id]; ok {
				if sw.messageID != 0 {
					prevID = sw.messageID
				}
				sw.messageID = sent.MessageId
			}
			defaultGames.mu.Unlock()
		}
		if prevID != 0 && prevID != sent.MessageId {
			_, _ = b.DeleteMessage(chat.Id, prevID, nil)
		}
	} else if res.prevMsgID != 0 {
		var kbPtr *gotgbot.InlineKeyboardMarkup
		if !res.solved {
			kb := renderSealWordBoardKeyboard(chat.Id)
			kbPtr = &kb
		}
		editGameMessage(b, chat.Id, res.prevMsgID, res.boardText, kbPtr)
		if res.doneMsg != "" {
			_, _ = msg.Reply(b, res.doneMsg, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		}
	}

	return ext.ContinueGroups
}

func (moduleStruct) cmdEndGame(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, user := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		return ext.EndGroups
	}

	isAdmin := chat_status.IsUserAdmin(b, chat.Id, user.Id)
	defaultGames.mu.Lock()
	stopped := false
	revealedTarget := ""
	if g, ok := defaultGames.letterTides[chat.Id]; ok && (isAdmin || g.hostID == user.Id) {
		if g.timer != nil {
			g.timer.Stop()
		}
		if g.lobbyTimer != nil {
			g.lobbyTimer.Stop()
		}
		delete(defaultGames.letterTides, chat.Id)
		stopped = true
	}
	if g, ok := defaultGames.sealWords[chat.Id]; ok && (isAdmin || g.hostID == user.Id) {
		if g.lobbyTmr != nil {
			g.lobbyTmr.Stop()
		}
		revealedTarget = strings.ToUpper(g.target)
		delete(defaultGames.sealWords, chat.Id)
		stopped = true
	}
	if _, ok := defaultGames.fishRushes[chat.Id]; ok && isAdmin {
		delete(defaultGames.fishRushes, chat.Id)
		stopped = true
	}
	defaultGames.mu.Unlock()

	if stopped {
		if revealedTarget != "" {
			_, _ = msg.Reply(b, fmt.Sprintf("⚓ Active game ended! The SealWord answer was: <code>%s</code>", revealedTarget), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		} else {
			_, _ = msg.Reply(b, "⚓ Active game ended. Harbour cleared!", nil)
		}
	} else {
		_, _ = msg.Reply(b, "🐟 No active game you can end right now.", nil)
	}
	return ext.EndGroups
}

func init() {
	RegisterLegacyModule("Games", 280, LoadGames)
}
