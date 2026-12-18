//go:build testtools

package modules

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/divkix/Alita_Robot/alita/db/crew"
)

func TestRenderPassportPNG(t *testing.T) {
	t.Parallel()

	stats := &crew.PassportStats{
		UserID:         893440184,
		DisplayName:    "Harshit",
		Username:       "synqd",
		ChatID:         -1001,
		GroupRank:      2,
		GroupTotal:     148,
		ChatMessages:   1428,
		ChatPoints:     2840,
		ChatWins:       11,
		GlobalMessages: 14920,
		GlobalPoints:   3500,
		GlobalWins:     34,
		ActiveGroups:   7,
		LongestWord:    "SHARKBITE",
		SecretsTitles:  6,
		SecretsRare:    2,
		CurrentStreak:  5,
		BestStreak:     12,
		KudosReceived:  24,
		ChatKudos:      8,
		DuelWins:       9,
		ChatDuelWins:   4,
		DailyClaims:    14,
		Rank:           crew.ComputeRank(3500),
	}

	data, err := renderPassportPNG(passportRenderInput{
		Stats:      stats,
		GroupTitle: "SealChats Community",
		WarnCount:  0,
		MaxWarns:   3,
	})
	if err != nil {
		t.Fatalf("renderPassportPNG() error = %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.Decode() error = %v", err)
	}
	if img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 396 {
		t.Fatalf("unexpected dimensions: %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestRenderCrewboardPNG(t *testing.T) {
	t.Parallel()

	entries := []crew.CrewboardEntry{
		{Position: 1, UserID: 1, DisplayName: "Marina", Messages: 2190, Points: 3410, Wins: 15, RankTitle: "First Mate"},
		{Position: 2, UserID: 2, DisplayName: "Harshit", Messages: 1428, Points: 2840, Wins: 11, RankTitle: "First Mate"},
		{Position: 3, UserID: 3, DisplayName: "Coral", Messages: 980, Points: 1920, Wins: 8, RankTitle: "Quartermaster"},
	}

	data, err := renderCrewboardPNG("SealChats Community", entries, 148, nil)
	if err != nil {
		t.Fatalf("renderCrewboardPNG() error = %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.Decode() error = %v", err)
	}
	if img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 540 {
		t.Fatalf("unexpected dimensions: %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}
