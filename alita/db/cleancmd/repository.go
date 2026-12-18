package cleancmd

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

const DefaultDelaySec = 2

// GetContext returns the chat's /cleancmd settings; a chat without a row defaults to disabled.
func GetContext(ctx context.Context, chatID int64) (*models.CleanCmdSettings, error) {
	if db.DB == nil {
		return &models.CleanCmdSettings{ChatID: chatID, DelaySec: DefaultDelaySec}, nil
	}
	row := &models.CleanCmdSettings{}
	err := db.GetRecordContext(ctx, row, models.CleanCmdSettings{ChatID: chatID})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &models.CleanCmdSettings{ChatID: chatID, DelaySec: DefaultDelaySec}, nil
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

// Set stores the enabled state and delay for a chat.
func Set(chatID int64, enabled bool, delaySec int) error {
	if db.DB == nil {
		return nil
	}
	if err := chats.EnsureChatInDb(chatID, ""); err != nil {
		return err
	}
	now := time.Now()
	return db.DB.Model(&models.CleanCmdSettings{}).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "delay_sec", "updated_at"}),
	}).Create(map[string]any{
		"chat_id":    chatID,
		"enabled":    enabled,
		"delay_sec":  delaySec,
		"created_at": now,
		"updated_at": now,
	}).Error
}
