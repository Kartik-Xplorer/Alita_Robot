package crew

import (
	"context"
	"strings"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
)

const (
	PointsPerMessage = 2
	PointsPerGameWin = 50
	flushInterval    = 30 * time.Second
)

// RankTier defines one of the 10 progressive Harbour Ranks.
type RankTier struct {
	Level     int
	Title     string
	MinPoints int64
}

// HarbourRanks holds all 10 progressive Harbour Ranks in ascending order.
var HarbourRanks = []RankTier{
	{Level: 1, Title: "Landlubber", MinPoints: 0},
	{Level: 2, Title: "Stowaway", MinPoints: 50},
	{Level: 3, Title: "Deckhand", MinPoints: 150},
	{Level: 4, Title: "Lookout", MinPoints: 300},
	{Level: 5, Title: "Helmsman", MinPoints: 600},
	{Level: 6, Title: "Navigator", MinPoints: 1000},
	{Level: 7, Title: "Quartermaster", MinPoints: 1600},
	{Level: 8, Title: "First Mate", MinPoints: 2500},
	{Level: 9, Title: "Harbour Captain", MinPoints: 3800},
	{Level: 10, Title: "Admiral of the Deep", MinPoints: 5500},
}

// RankInfo describes a member's current rank and progress toward the next rank.
type RankInfo struct {
	Level        int
	Title        string
	NextTitle    string
	ProgressPct  int
	PointsToNext int64
	MaxRank      bool
}

// ComputeRank calculates the member's Harbour Rank and progress percentage across all 10 ranks.
func ComputeRank(points int64) RankInfo {
	if points < 0 {
		points = 0
	}
	idx := 0
	for i, r := range HarbourRanks {
		if points >= r.MinPoints {
			idx = i
		}
	}
	cur := HarbourRanks[idx]
	if idx == len(HarbourRanks)-1 {
		return RankInfo{
			Level:       cur.Level,
			Title:       cur.Title,
			NextTitle:   "Max Rank",
			ProgressPct: 100,
			MaxRank:     true,
		}
	}
	next := HarbourRanks[idx+1]
	span := next.MinPoints - cur.MinPoints
	earned := points - cur.MinPoints
	pct := 0
	if span > 0 {
		pct = int((earned * 100) / span)
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return RankInfo{
		Level:        cur.Level,
		Title:        cur.Title,
		NextTitle:    next.Title,
		ProgressPct:  pct,
		PointsToNext: next.MinPoints - points,
	}
}

type chatUserKey struct {
	chatID int64
	userID int64
}

type globalDelta struct {
	displayName    string
	username       string
	messages       int64
	points         int64
	letterTideWins int
	sealWordWins   int
	fishRushWins   int
	longestWord    string
	secretsTitles  int
	secretsRare    int
}

type chatDelta struct {
	messages int64
	points   int64
	gameWins int
}

// PassportStats aggregates all global and current-group metrics for rendering /passport.
type PassportStats struct {
	UserID         int64
	DisplayName    string
	Username       string
	ChatID         int64
	GroupRank      int
	GroupTotal     int
	ChatMessages   int64
	ChatPoints     int64
	ChatWins       int
	GlobalMessages int64
	GlobalPoints   int64
	GlobalWins     int
	ActiveGroups   int
	LongestWord    string
	SecretsTitles  int
	SecretsRare    int
	Rank           RankInfo
}

// CrewboardEntry holds a single row for the group-only /crewboard leaderboard.
type CrewboardEntry struct {
	Position    int
	UserID      int64
	DisplayName string
	Username    string
	Messages    int64
	Points      int64
	Wins        int
	RankTitle   string
}

type crewTracker struct {
	mu            sync.Mutex
	flushMu       sync.Mutex
	pendingGlobal map[int64]*globalDelta
	pendingChat   map[chatUserKey]*chatDelta
}

var defaultTracker = &crewTracker{
	pendingGlobal: make(map[int64]*globalDelta),
	pendingChat:   make(map[chatUserKey]*chatDelta),
}

// RegisterFlusher schedules periodic batched DB flushes for crew activity counters.
func RegisterFlusher() {
	jobs.Register("crewFlush", flushInterval, func(ctx context.Context) error {
		return FlushContext(ctx)
	})
}

func (t *crewTracker) ensureGlobalLocked(userID int64, displayName, username string) *globalDelta {
	d, ok := t.pendingGlobal[userID]
	if !ok {
		d = &globalDelta{}
		t.pendingGlobal[userID] = d
	}
	if displayName != "" {
		d.displayName = displayName
	}
	if username != "" {
		d.username = username
	}
	return d
}

func (t *crewTracker) ensureChatLocked(chatID, userID int64) *chatDelta {
	key := chatUserKey{chatID: chatID, userID: userID}
	d, ok := t.pendingChat[key]
	if !ok {
		d = &chatDelta{}
		t.pendingChat[key] = d
	}
	return d
}

// RecordMessage increments in-memory global and per-group message & point counters.
func RecordMessage(chatID, userID int64, displayName, username string) {
	if chatID == 0 || userID == 0 {
		return
	}
	defaultTracker.mu.Lock()
	defer defaultTracker.mu.Unlock()

	g := defaultTracker.ensureGlobalLocked(userID, displayName, username)
	g.messages++
	g.points += PointsPerMessage

	c := defaultTracker.ensureChatLocked(chatID, userID)
	c.messages++
	c.points += PointsPerMessage
}

// RecordGameWin records a mini-game win (+PointsPerGameWin) both globally and in the group.
func RecordGameWin(chatID, userID int64, displayName, username, gameType, bestWord string) {
	if userID == 0 {
		return
	}
	defaultTracker.mu.Lock()
	defer defaultTracker.mu.Unlock()

	g := defaultTracker.ensureGlobalLocked(userID, displayName, username)
	g.points += PointsPerGameWin
	switch strings.ToLower(gameType) {
	case "lettertide":
		g.letterTideWins++
	case "sealword":
		g.sealWordWins++
	case "fishrush":
		g.fishRushWins++
	}
	w := strings.ToUpper(strings.TrimSpace(bestWord))
	if len(w) > len(g.longestWord) {
		g.longestWord = w
	}

	if chatID != 0 {
		c := defaultTracker.ensureChatLocked(chatID, userID)
		c.points += PointsPerGameWin
		c.gameWins++
	}
}

// RecordSecretDiscovery updates the member's highest unlocked SEAL Magic title and rare counts.
func RecordSecretDiscovery(userID int64, titlesCount, rareCount int) {
	if userID == 0 {
		return
	}
	defaultTracker.mu.Lock()
	defer defaultTracker.mu.Unlock()

	g := defaultTracker.ensureGlobalLocked(userID, "", "")
	if titlesCount > g.secretsTitles {
		g.secretsTitles = titlesCount
	}
	if rareCount > g.secretsRare {
		g.secretsRare = rareCount
	}
}

// FlushContext drains buffered in-memory deltas and writes them in batches to PostgreSQL.
func FlushContext(ctx context.Context) error {
	defaultTracker.flushMu.Lock()
	defer defaultTracker.flushMu.Unlock()

	defaultTracker.mu.Lock()
	if len(defaultTracker.pendingGlobal) == 0 && len(defaultTracker.pendingChat) == 0 {
		defaultTracker.mu.Unlock()
		return nil
	}
	globals := defaultTracker.pendingGlobal
	chatsMap := defaultTracker.pendingChat
	defaultTracker.pendingGlobal = make(map[int64]*globalDelta)
	defaultTracker.pendingChat = make(map[chatUserKey]*chatDelta)
	defaultTracker.mu.Unlock()

	if db.DB == nil {
		return nil
	}

	now := time.Now().UTC()
	for uid, d := range globals {
		err := db.DB.WithContext(ctx).Exec(`
			INSERT INTO crew_global_stats (
				user_id, display_name, username, total_messages, harbour_points,
				letter_tide_wins, sealword_wins, fishrush_wins, longest_word,
				secrets_titles, secrets_rare, first_seen_at, last_seen_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET
				display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE crew_global_stats.display_name END,
				username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE crew_global_stats.username END,
				total_messages = crew_global_stats.total_messages + EXCLUDED.total_messages,
				harbour_points = crew_global_stats.harbour_points + EXCLUDED.harbour_points,
				letter_tide_wins = crew_global_stats.letter_tide_wins + EXCLUDED.letter_tide_wins,
				sealword_wins = crew_global_stats.sealword_wins + EXCLUDED.sealword_wins,
				fishrush_wins = crew_global_stats.fishrush_wins + EXCLUDED.fishrush_wins,
				longest_word = CASE WHEN length(EXCLUDED.longest_word) > length(crew_global_stats.longest_word) THEN EXCLUDED.longest_word ELSE crew_global_stats.longest_word END,
				secrets_titles = GREATEST(crew_global_stats.secrets_titles, EXCLUDED.secrets_titles),
				secrets_rare = GREATEST(crew_global_stats.secrets_rare, EXCLUDED.secrets_rare),
				last_seen_at = EXCLUDED.last_seen_at
		`, uid, d.displayName, d.username, d.messages, d.points,
			d.letterTideWins, d.sealWordWins, d.fishRushWins, d.longestWord,
			d.secretsTitles, d.secretsRare, now, now).Error
		if err != nil {
			log.Debugf("[Crew] Failed to flush global stats for user %d: %v", uid, err)
		}
	}

	for key, d := range chatsMap {
		err := db.DB.WithContext(ctx).Exec(`
			INSERT INTO crew_chat_stats (
				chat_id, user_id, messages, harbour_points, game_wins, first_seen_at, last_seen_at
			) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (chat_id, user_id) DO UPDATE SET
				messages = crew_chat_stats.messages + EXCLUDED.messages,
				harbour_points = crew_chat_stats.harbour_points + EXCLUDED.harbour_points,
				game_wins = crew_chat_stats.game_wins + EXCLUDED.game_wins,
				last_seen_at = EXCLUDED.last_seen_at
		`, key.chatID, key.userID, d.messages, d.points, d.gameWins, now, now).Error
		if err != nil {
			log.Debugf("[Crew] Failed to flush chat stats (%d, %d): %v", key.chatID, key.userID, err)
		}
	}

	return nil
}

// GetPassportData returns combined global + local stats (including unflushed deltas) for /passport.
func GetPassportData(ctx context.Context, chatID, userID int64, fallbackName, fallbackUsername string) (*PassportStats, error) {
	// Flush latest deltas so SQL rankings & counts are exact.
	if db.DB != nil {
		_ = FlushContext(ctx)
	}

	res := &PassportStats{
		UserID:      userID,
		DisplayName: fallbackName,
		Username:    fallbackUsername,
		ChatID:      chatID,
	}

	if db.DB != nil {
		var gRow models.CrewGlobalStats
		if err := db.DB.WithContext(ctx).Where("user_id = ?", userID).First(&gRow).Error; err == nil {
			if gRow.DisplayName != "" {
				res.DisplayName = gRow.DisplayName
			}
			if gRow.Username != "" {
				res.Username = gRow.Username
			}
			res.GlobalMessages = gRow.TotalMessages
			res.GlobalPoints = gRow.HarbourPoints
			res.GlobalWins = gRow.LetterTideWins + gRow.SealWordWins + gRow.FishRushWins
			res.LongestWord = gRow.LongestWord
			res.SecretsTitles = gRow.SecretsTitles
			res.SecretsRare = gRow.SecretsRare
		}

		var activeCount int64
		_ = db.DB.WithContext(ctx).Model(&models.CrewChatStats{}).Where("user_id = ?", userID).Count(&activeCount).Error
		res.ActiveGroups = int(activeCount)

		var cRow models.CrewChatStats
		if err := db.DB.WithContext(ctx).Where("chat_id = ? AND user_id = ?", chatID, userID).First(&cRow).Error; err == nil {
			res.ChatMessages = cRow.Messages
			res.ChatPoints = cRow.HarbourPoints
			res.ChatWins = cRow.GameWins
		}

		var totalInChat int64
		_ = db.DB.WithContext(ctx).Model(&models.CrewChatStats{}).Where("chat_id = ?", chatID).Count(&totalInChat).Error
		res.GroupTotal = int(totalInChat)

		if res.ChatPoints > 0 || res.ChatMessages > 0 {
			var higherCount int64
			_ = db.DB.WithContext(ctx).Model(&models.CrewChatStats{}).
				Where("chat_id = ? AND (harbour_points > ? OR (harbour_points = ? AND messages > ?))",
					chatID, res.ChatPoints, res.ChatPoints, res.ChatMessages).
				Count(&higherCount).Error
			res.GroupRank = int(higherCount) + 1
		} else if res.GroupTotal > 0 {
			res.GroupRank = res.GroupTotal
		} else {
			res.GroupRank = 1
			res.GroupTotal = 1
		}
	} else {
		// Fallback when DB is nil (unit tests)
		defaultTracker.mu.Lock()
		if g, ok := defaultTracker.pendingGlobal[userID]; ok {
			res.GlobalMessages = g.messages
			res.GlobalPoints = g.points
			res.GlobalWins = g.letterTideWins + g.sealWordWins + g.fishRushWins
			res.LongestWord = g.longestWord
			res.SecretsTitles = g.secretsTitles
			res.SecretsRare = g.secretsRare
		}
		if c, ok := defaultTracker.pendingChat[chatUserKey{chatID: chatID, userID: userID}]; ok {
			res.ChatMessages = c.messages
			res.ChatPoints = c.points
			res.ChatWins = c.gameWins
			res.ActiveGroups = 1
		}
		defaultTracker.mu.Unlock()
		res.GroupRank = 1
		res.GroupTotal = 1
	}

	if res.ActiveGroups == 0 && res.GlobalMessages > 0 {
		res.ActiveGroups = 1
	}
	res.Rank = ComputeRank(res.GlobalPoints)
	return res, nil
}

// GetGroupCrewboard returns the Top N members in the specified group (group-only, no global leaderboard).
func GetGroupCrewboard(ctx context.Context, chatID int64, limit int) ([]CrewboardEntry, int64, error) {
	if limit <= 0 {
		limit = 10
	}
	if db.DB == nil {
		return nil, 0, nil
	}
	_ = FlushContext(ctx)

	type joinedRow struct {
		UserID        int64
		Messages      int64
		HarbourPoints int64
		GameWins      int
		DisplayName   string
		Username      string
		GlobalPoints  int64
	}
	var rows []joinedRow
	err := db.DB.WithContext(ctx).Table("crew_chat_stats AS c").
		Select("c.user_id, c.messages, c.harbour_points, c.game_wins, COALESCE(g.display_name, '') AS display_name, COALESCE(g.username, '') AS username, COALESCE(g.harbour_points, 0) AS global_points").
		Joins("LEFT JOIN crew_global_stats AS g ON g.user_id = c.user_id").
		Where("c.chat_id = ?", chatID).
		Order("c.harbour_points DESC, c.messages DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}

	var totalMembers int64
	_ = db.DB.WithContext(ctx).Model(&models.CrewChatStats{}).Where("chat_id = ?", chatID).Count(&totalMembers).Error

	entries := make([]CrewboardEntry, 0, len(rows))
	for i, r := range rows {
		name := r.DisplayName
		if name == "" && r.Username != "" {
			name = "@" + r.Username
		}
		if name == "" {
			name = "Sailor"
		}
		entries = append(entries, CrewboardEntry{
			Position:    i + 1,
			UserID:      r.UserID,
			DisplayName: name,
			Username:    r.Username,
			Messages:    r.Messages,
			Points:      r.HarbourPoints,
			Wins:        r.GameWins,
			RankTitle:   ComputeRank(r.GlobalPoints).Title,
		})
	}
	// Avoid unused import warning for clause if needed later.
	_ = clause.Column{}
	return entries, totalMembers, nil
}
