package models

import "time"

// CrewGlobalStats stores per-user metrics aggregated across every group SealedAgent observes.
type CrewGlobalStats struct {
	UserID         int64     `gorm:"primaryKey;column:user_id"`
	DisplayName    string    `gorm:"column:display_name;not null;default:''"`
	Username       string    `gorm:"column:username;not null;default:''"`
	TotalMessages  int64     `gorm:"column:total_messages;not null;default:0"`
	HarbourPoints  int64     `gorm:"column:harbour_points;not null;default:0"`
	LetterTideWins int       `gorm:"column:letter_tide_wins;not null;default:0"`
	SealWordWins   int       `gorm:"column:sealword_wins;not null;default:0"`
	FishRushWins   int       `gorm:"column:fishrush_wins;not null;default:0"`
	LongestWord    string    `gorm:"column:longest_word;not null;default:''"`
	SecretsTitles  int       `gorm:"column:secrets_titles;not null;default:0"`
	SecretsRare    int       `gorm:"column:secrets_rare;not null;default:0"`
	CurrentStreak  int       `gorm:"column:current_streak;not null;default:0"`
	BestStreak     int       `gorm:"column:best_streak;not null;default:0"`
	LastStreakDay  string    `gorm:"column:last_streak_day;not null;default:''"`
	LastDailyDay   string    `gorm:"column:last_daily_day;not null;default:''"`
	KudosReceived  int       `gorm:"column:kudos_received;not null;default:0"`
	DuelWins       int       `gorm:"column:duel_wins;not null;default:0"`
	DailyClaims    int       `gorm:"column:daily_claims;not null;default:0"`
	FirstSeenAt    time.Time `gorm:"column:first_seen_at"`
	LastSeenAt     time.Time `gorm:"column:last_seen_at"`
}

// TableName returns the database table name.
func (CrewGlobalStats) TableName() string {
	return "crew_global_stats"
}

// CrewChatStats stores per-user metrics scoped to a single group chat.
type CrewChatStats struct {
	ChatID        int64     `gorm:"primaryKey;column:chat_id"`
	UserID        int64     `gorm:"primaryKey;column:user_id"`
	Messages      int64     `gorm:"column:messages;not null;default:0"`
	HarbourPoints int64     `gorm:"column:harbour_points;not null;default:0"`
	GameWins      int       `gorm:"column:game_wins;not null;default:0"`
	KudosReceived int       `gorm:"column:kudos_received;not null;default:0"`
	DuelWins      int       `gorm:"column:duel_wins;not null;default:0"`
	FirstSeenAt   time.Time `gorm:"column:first_seen_at"`
	LastSeenAt    time.Time `gorm:"column:last_seen_at"`
}

// TableName returns the database table name.
func (CrewChatStats) TableName() string {
	return "crew_chat_stats"
}
