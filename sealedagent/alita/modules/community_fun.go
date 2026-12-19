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
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/crew"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

var communityFunModule = moduleStruct{
	moduleName: "CommunityFun",
}

type triviaQuestion struct {
	category string
	question string
	options  [4]string
	correct  int
}

var triviaBank = []triviaQuestion{
	{category: "Ocean", question: "How many hearts does an octopus have?", options: [4]string{"1", "2", "3", "4"}, correct: 2},
	{category: "Ocean", question: "Which is the largest ocean on Earth?", options: [4]string{"Atlantic", "Indian", "Pacific", "Arctic"}, correct: 2},
	{category: "Ocean", question: "What is a group of seals on land called?", options: [4]string{"Pod", "Rookery", "School", "Flock"}, correct: 1},
	{category: "Ocean", question: "Which marine animal has the loudest call on Earth?", options: [4]string{"Orca", "Blue Whale", "Sperm Whale", "Dolphin"}, correct: 2},
	{category: "Ocean", question: "What percentage of Earth's oxygen is produced by the ocean?", options: [4]string{"About 15%", "About 30%", "Over 50%", "Over 90%"}, correct: 2},
	{category: "Science", question: "What planet has the most confirmed moons?", options: [4]string{"Jupiter", "Saturn", "Uranus", "Neptune"}, correct: 1},
	{category: "Science", question: "What is the chemical symbol for Gold?", options: [4]string{"Gd", "Ag", "Au", "Go"}, correct: 2},
	{category: "Science", question: "Which gas makes up ~78% of Earth's atmosphere?", options: [4]string{"Oxygen", "Nitrogen", "Carbon Dioxide", "Argon"}, correct: 1},
	{category: "Tech", question: "Which programming language powers SealedAgent?", options: [4]string{"Python", "Rust", "Go", "TypeScript"}, correct: 2},
	{category: "Tech", question: "What does HTTP stand for?", options: [4]string{"HyperText Transfer Protocol", "High Transfer Text Process", "Hyperlink Transport Tool", "Host Text Protocol"}, correct: 0},
	{category: "Tech", question: "In computing, 1 kilobyte (binary KiB) equals how many bytes?", options: [4]string{"1000", "1024", "512", "2048"}, correct: 1},
	{category: "Geography", question: "Which country has the longest coastline in the world?", options: [4]string{"Russia", "Indonesia", "Canada", "Australia"}, correct: 2},
	{category: "Geography", question: "What is the deepest known point in Earth's oceans?", options: [4]string{"Tonga Trench", "Mariana Trench", "Java Trench", "Puerto Rico Trench"}, correct: 1},
	{category: "General", question: "How many squares are on a standard chessboard?", options: [4]string{"48", "56", "64", "72"}, correct: 2},
	{category: "General", question: "Which element has atomic number 1?", options: [4]string{"Helium", "Hydrogen", "Lithium", "Carbon"}, correct: 1},
	{category: "Ocean", question: "Which fish can actually blink with eyelids?", options: [4]string{"Great White Shark", "Salmon", "Clownfish", "Seahorse"}, correct: 0},
}

type wyrPrompt struct {
	a string
	b string
}

var wyrBank = []wyrPrompt{
	{a: "Explore the deepest ocean trench", b: "Travel to Mars"},
	{a: "Always speak in rhymes", b: "Never use emojis again"},
	{a: "Have a pet baby seal", b: "Have a pet mini octopus"},
	{a: "Live on a luxury yacht", b: "Live in an underwater dome"},
	{a: "Only eat sushi for a year", b: "Only eat pizza for a year"},
	{a: "Know every language on Earth", b: "Talk to marine animals"},
	{a: "Never get stuck in traffic", b: "Never wait for slow Wi-Fi"},
	{a: "Wake up at 5 AM energized", b: "Only need 4 hours of sleep"},
	{a: "Read minds for 10 minutes/day", b: "Be invisible for 10 minutes/day"},
	{a: "Win a trivia night solo", b: "Carry your squad in Spy"},
}

var eightBallAnswers = []string{
	"🦭 The Ancient Seal nods yes.",
	"🌊 Smooth sailing ahead — definitely!",
	"⚓ Anchored in certainty: Yes.",
	"🐚 The magic shell says: Without a doubt.",
	"🐟 Ask again after feeding the fish.",
	"🌫️ Foggy waters... try asking again later.",
	"🐬 The dolphins are still debating this.",
	"🦑 Tentacles tangled — cannot predict right now.",
	"🚫 Rough seas ahead. Don't count on it.",
	"🏴‍☠️ My compass points to No.",
	"🦀 The crabs say: Very doubtful.",
	"🌊 Better not tell you now — keep swimming.",
}

type activeTrivia struct {
	id        string
	chatID    int64
	messageID int64
	q         triviaQuestion
	answered  map[int64]bool
	winners   []string
	tmr       *time.Timer
}

type activeWYR struct {
	id        string
	chatID    int64
	messageID int64
	prompt    wyrPrompt
	votes     map[int64]int // 0 or 1
}

type memQuote struct {
	Author string
	Text   string
	By     string
}

type funManager struct {
	mu       sync.Mutex
	trivias  map[int64]*activeTrivia
	wyrs     map[string]*activeWYR
	quotes   map[int64][]memQuote // nil-DB fallback
	randIntN func(int) int
}

func newFunManager() *funManager {
	return &funManager{
		trivias:  make(map[int64]*activeTrivia),
		wyrs:     make(map[string]*activeWYR),
		quotes:   make(map[int64][]memQuote),
		randIntN: rand.IntN,
	}
}

var defaultFun = newFunManager()

// LoadCommunityFun registers /trivia, /wyr, /quote, and /8ball.
func LoadCommunityFun(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandler(handlers.NewCommand("trivia", communityFunModule.cmdTrivia))
	dispatcher.AddHandler(handlers.NewCommand("wyr", communityFunModule.cmdWYR))
	dispatcher.AddHandler(handlers.NewCommand("quote", communityFunModule.cmdQuote))
	dispatcher.AddHandler(handlers.NewCommand("8ball", communityFunModule.cmd8Ball))
	dispatcher.AddHandler(handlers.NewCommand("flip", communityFunModule.cmdFlip))
	dispatcher.AddHandler(handlers.NewCommand("ship", communityFunModule.cmdShip))

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_triv"), communityFunModule.cbTrivia))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("game_wyr"), communityFunModule.cbWYR))
	log.Info("[Modules] CommunityFun module loaded")
}

// ---------- /trivia ----------

func renderTriviaKeyboard(t *activeTrivia) gotgbot.InlineKeyboardMarkup {
	labels := [4]string{"A", "B", "C", "D"}
	var rows [][]gotgbot.InlineKeyboardButton
	for i := 0; i < 4; i++ {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{
				Text:         fmt.Sprintf("%s) %s", labels[i], t.q.options[i]),
				CallbackData: encodeCallbackData("game_triv", map[string]string{"c": strconv.FormatInt(t.chatID, 10), "id": t.id, "o": strconv.Itoa(i)}),
			},
		})
	}
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (moduleStruct) cmdTrivia(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil {
		return ext.EndGroups
	}
	msg, chat := ctx.EffectiveMessage, ctx.EffectiveChat
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "🧠 Play /trivia inside a group chat with your crew!", nil)
		return ext.EndGroups
	}

	defaultFun.mu.Lock()
	if _, exists := defaultFun.trivias[chat.Id]; exists {
		defaultFun.mu.Unlock()
		_, _ = msg.Reply(b, "🧠 A Trivia question is already open in this chat!", nil)
		return ext.EndGroups
	}
	q := triviaBank[defaultFun.randIntN(len(triviaBank))]
	t := &activeTrivia{
		id:       strconv.FormatInt(time.Now().UnixNano(), 36),
		chatID:   chat.Id,
		q:        q,
		answered: make(map[int64]bool),
	}
	defaultFun.trivias[chat.Id] = t
	defaultFun.mu.Unlock()

	kb := renderTriviaKeyboard(t)
	sent, err := msg.Reply(b, fmt.Sprintf(
		"🧠 <b>HARBOUR TRIVIA · %s</b>\n\n%s\n\n<i>20 seconds · +20 pts for correct answers!</i>",
		html.EscapeString(q.category), html.EscapeString(q.question),
	), &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	if err != nil {
		defaultFun.mu.Lock()
		delete(defaultFun.trivias, chat.Id)
		defaultFun.mu.Unlock()
		return ext.EndGroups
	}

	defaultFun.mu.Lock()
	if cur, ok := defaultFun.trivias[chat.Id]; ok && cur == t {
		t.messageID = sent.MessageId
		t.tmr = time.AfterFunc(20*time.Second, func() {
			defaultFun.mu.Lock()
			cur, exists := defaultFun.trivias[chat.Id]
			if !exists || cur != t {
				defaultFun.mu.Unlock()
				return
			}
			delete(defaultFun.trivias, chat.Id)
			winners := append([]string(nil), cur.winners...)
			ans := cur.q.options[cur.q.correct]
			ques := cur.q.question
			msgID := cur.messageID
			defaultFun.mu.Unlock()

			winLine := "🐟 Nobody got it this time!"
			if len(winners) > 0 {
				winLine = "🏆 <b>Winners (+20 pts):</b> " + html.EscapeString(strings.Join(winners, ", "))
			}
			editGameMessage(b, chat.Id, msgID, fmt.Sprintf(
				"🧠 <b>TRIVIA CLOSED</b>\n\n%s\n\n✅ <b>Answer:</b> %s\n%s",
				html.EscapeString(ques), html.EscapeString(ans), winLine,
			), nil)
		})
	}
	defaultFun.mu.Unlock()
	return ext.EndGroups
}

func (moduleStruct) cbTrivia(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_triv")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	chatStr, _ := decoded.Field("c")
	id, _ := decoded.Field("id")
	optStr, _ := decoded.Field("o")
	chatID, err1 := strconv.ParseInt(chatStr, 10, 64)
	opt, err2 := strconv.Atoi(optStr)
	if err1 != nil || err2 != nil {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultFun.mu.Lock()
	t, exists := defaultFun.trivias[chatID]
	if !exists || t.id != id {
		defaultFun.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "Time's up for this trivia question!"})
		return ext.EndGroups
	}
	if t.answered[query.From.Id] {
		defaultFun.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "You already answered this question!"})
		return ext.EndGroups
	}
	t.answered[query.From.Id] = true
	correct := opt == t.q.correct
	name := playerDisplayName(&query.From)
	if correct {
		t.winners = append(t.winners, name)
	}
	defaultFun.mu.Unlock()

	if correct {
		crew.RecordBonusPoints(chatID, query.From.Id, name, query.From.Username, 20, false)
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "✅ Spot on! +20 Harbour Points!"})
	} else {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "❌ Not quite — wait for the reveal!"})
	}
	return ext.EndGroups
}

// ---------- /wyr (Would You Rather) ----------

func renderWYR(w *activeWYR) (string, gotgbot.InlineKeyboardMarkup) {
	c0, c1 := 0, 0
	for _, v := range w.votes {
		if v == 0 {
			c0++
		} else {
			c1++
		}
	}
	total := c0 + c1
	p0, p1 := 0, 0
	if total > 0 {
		p0 = (c0 * 100) / total
		p1 = 100 - p0
	}
	text := fmt.Sprintf(
		"⚖️ <b>WOULD YOU RATHER?</b>\n\n"+
			"🅰️ %s — <b>%d%%</b> (%d)\n"+
			"🅱️ %s — <b>%d%%</b> (%d)",
		html.EscapeString(w.prompt.a), p0, c0,
		html.EscapeString(w.prompt.b), p1, c1,
	)
	kb := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: fmt.Sprintf("🅰️ (%d)", c0), Style: "primary", CallbackData: encodeCallbackData("game_wyr", map[string]string{"id": w.id, "o": "0"})},
				{Text: fmt.Sprintf("🅱️ (%d)", c1), Style: "success", CallbackData: encodeCallbackData("game_wyr", map[string]string{"id": w.id, "o": "1"})},
			},
		},
	}
	return text, kb
}

func (moduleStruct) cmdWYR(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil {
		return ext.EndGroups
	}
	msg, chat := ctx.EffectiveMessage, ctx.EffectiveChat
	defaultFun.mu.Lock()
	w := &activeWYR{
		id:     strconv.FormatInt(time.Now().UnixNano(), 36),
		chatID: chat.Id,
		prompt: wyrBank[defaultFun.randIntN(len(wyrBank))],
		votes:  make(map[int64]int),
	}
	defaultFun.wyrs[w.id] = w
	text, kb := renderWYR(w)
	defaultFun.mu.Unlock()

	sent, err := msg.Reply(b, text, &gotgbot.SendMessageOpts{
		ParseMode:   formatting.HTML,
		ReplyMarkup: kb,
	})
	if err == nil && sent != nil {
		defaultFun.mu.Lock()
		w.messageID = sent.MessageId
		defaultFun.mu.Unlock()
	}
	return ext.EndGroups
}

func (moduleStruct) cbWYR(b *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok || query == nil {
		return ext.EndGroups
	}
	decoded, ok := decodeCallbackData(query.Data, "game_wyr")
	if !ok {
		return answerInvalidCallback(b, ctx, query)
	}
	id, _ := decoded.Field("id")
	optStr, _ := decoded.Field("o")
	opt, err := strconv.Atoi(optStr)
	if err != nil || (opt != 0 && opt != 1) {
		return answerInvalidCallback(b, ctx, query)
	}

	defaultFun.mu.Lock()
	w, exists := defaultFun.wyrs[id]
	if !exists {
		defaultFun.mu.Unlock()
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "This poll has expired."})
		return ext.EndGroups
	}
	w.votes[query.From.Id] = opt
	text, kb := renderWYR(w)
	msgID := w.messageID
	chatID := w.chatID
	defaultFun.mu.Unlock()

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "🗳️ Vote recorded!"})
	editGameMessage(b, chatID, msgID, text, &kb)
	return ext.EndGroups
}

// ---------- /quote (Group Hall of Fame) ----------

func (moduleStruct) cmdQuote(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil || ctx.EffectiveChat == nil || ctx.EffectiveUser == nil {
		return ext.EndGroups
	}
	msg, chat, sender := ctx.EffectiveMessage, ctx.EffectiveChat, ctx.EffectiveUser
	if !isGroupChat(chat) {
		_, _ = msg.Reply(b, "💬 /quote saves and recalls legendary messages inside group chats!", nil)
		return ext.EndGroups
	}
	trCtx := tracing.UpdateContext(ctx)

	if msg.ReplyToMessage != nil {
		src := msg.ReplyToMessage
		qText := strings.TrimSpace(src.Text)
		if qText == "" {
			qText = strings.TrimSpace(src.Caption)
		}
		if qText == "" {
			_, _ = msg.Reply(b, "💬 Reply to a text message to save it as a quote!", nil)
			return ext.EndGroups
		}
		if len([]rune(qText)) > 500 {
			qText = string([]rune(qText)[:500]) + "…"
		}
		author := "Sailor"
		if src.From != nil {
			author = playerDisplayName(src.From)
		}
		savedBy := playerDisplayName(sender)

		if db.DB != nil {
			_ = db.DB.WithContext(trCtx).Exec(
				`INSERT INTO group_quotes (chat_id, author_name, quote_text, saved_by) VALUES (?, ?, ?, ?)`,
				chat.Id, author, qText, savedBy,
			).Error
		} else {
			defaultFun.mu.Lock()
			defaultFun.quotes[chat.Id] = append(defaultFun.quotes[chat.Id], memQuote{Author: author, Text: qText, By: savedBy})
			defaultFun.mu.Unlock()
		}
		_, _ = msg.Reply(b, fmt.Sprintf("📜 <b>Saved to Harbour Lore!</b>\n\n<blockquote>%s</blockquote>\n— <i>%s</i>", html.EscapeString(qText), html.EscapeString(author)), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}

	var picked memQuote
	found := false
	if db.DB != nil {
		var row struct {
			AuthorName string `gorm:"column:author_name"`
			QuoteText  string `gorm:"column:quote_text"`
			SavedBy    string `gorm:"column:saved_by"`
		}
		if err := db.DB.WithContext(trCtx).Raw(
			`SELECT author_name, quote_text, saved_by FROM group_quotes WHERE chat_id = ? ORDER BY RANDOM() LIMIT 1`,
			chat.Id,
		).Scan(&row).Error; err == nil && row.QuoteText != "" {
			picked = memQuote{Author: row.AuthorName, Text: row.QuoteText, By: row.SavedBy}
			found = true
		}
	} else {
		defaultFun.mu.Lock()
		list := defaultFun.quotes[chat.Id]
		if len(list) > 0 {
			picked = list[defaultFun.randIntN(len(list))]
			found = true
		}
		defaultFun.mu.Unlock()
	}

	if !found {
		_, _ = msg.Reply(b, "📜 No saved quotes in this harbour yet! Reply to a funny message with <code>/quote</code> to save it.", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	_, _ = msg.Reply(b, fmt.Sprintf("📜 <b>Harbour Lore</b>\n\n<blockquote>%s</blockquote>\n— <i>%s</i>", html.EscapeString(picked.Text), html.EscapeString(picked.Author)), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

// ---------- /8ball ----------

func (moduleStruct) cmd8Ball(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil {
		return ext.EndGroups
	}
	msg := ctx.EffectiveMessage
	q := strings.TrimSpace(strings.Join(ctx.Args()[1:], " "))
	if q == "" {
		_, _ = msg.Reply(b, "🎱 Ask the ocean a yes/no question! Example: <code>/8ball Will I win SealWord today?</code>", &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return ext.EndGroups
	}
	defaultFun.mu.Lock()
	ans := eightBallAnswers[defaultFun.randIntN(len(eightBallAnswers))]
	defaultFun.mu.Unlock()
	_, _ = msg.Reply(b, fmt.Sprintf("🎱 <i>%s</i>\n\n<b>%s</b>", html.EscapeString(q), ans), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

// ---------- /flip ----------

func (moduleStruct) cmdFlip(b *gotgbot.Bot, ctx *ext.Context) error {
	if ctx == nil || ctx.EffectiveMessage == nil {
		return ext.EndGroups
	}
	msg := ctx.EffectiveMessage
	defaultFun.mu.Lock()
	isHeads := defaultFun.randIntN(2) == 0
	defaultFun.mu.Unlock()

	outcome := "Heads"
	if !isHeads {
		outcome = "Tails"
	}

	call := ""
	if args := ctx.Args()[1:]; len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "h", "head", "heads":
			call = "Heads"
		case "t", "tail", "tails":
			call = "Tails"
		}
	}

	if call != "" {
		if call == outcome {
			_, _ = msg.Reply(b, fmt.Sprintf("🪙 <b>%s!</b> — You called it right!", outcome), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		} else {
			_, _ = msg.Reply(b, fmt.Sprintf("🪙 <b>%s!</b> — Tough luck, you called %s.", outcome, call), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		}
		return ext.EndGroups
	}

	_, _ = msg.Reply(b, fmt.Sprintf("🪙 The Seal Coin landed on <b>%s</b>!", outcome), &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	return ext.EndGroups
}

func init() {
	RegisterLegacyModule("CommunityFun", 290, LoadCommunityFun)
}
