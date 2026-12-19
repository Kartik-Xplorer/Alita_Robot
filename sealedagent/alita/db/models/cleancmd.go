package models

import "time"

// CleanCmdSettings stores per-chat automatic command-message cleanup preferences.
type CleanCmdSettings struct {
	ChatID    int64     `gorm:"primaryKey;column:chat_id"`
	Enabled   bool      `gorm:"column:enabled;not null;default:false"`
	DelaySec  int       `gorm:"column:delay_sec;not null;default:2"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// TableName returns the database table name.
func (CleanCmdSettings) TableName() string {
	return "cleancmd_settings"
}
