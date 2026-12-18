//go:build testtools

package modules

import (
	"context"
	"strings"
	"testing"

	"github.com/divkix/Alita_Robot/alita/db/crew"
)

func TestSocialGames_DuelChainKudosDaily(t *testing.T) {
	t.Parallel()

	if resolveDuelWinner("cannon", "net") != 1 || resolveDuelWinner("net", "shield") != 1 || resolveDuelWinner("shield", "cannon") != 1 {
		t.Fatalf("unexpected duel RPS resolution")
	}
	if resolveDuelWinner("net", "cannon") != 2 || resolveDuelWinner("shield", "shield") != 0 {
		t.Fatalf("unexpected duel loss/draw resolution")
	}

	if !isThankYouReply("Thanks!") || !isThankYouReply("🫡") || isThankYouReply("hello world") {
		t.Fatalf("unexpected isThankYouReply result")
	}

	sg := newSocialGamesManager()
	sg.chains[-2001] = &wordChainGame{
		chatID:    -2001,
		hostID:    1,
		lastWord:  "shark",
		lastUser:  1,
		count:     1,
		usedWords: map[string]bool{"shark": true},
	}
	// Same user back-to-back is ignored.
	if handled, _ := sg.processWordChain(-2001, 1, "Alice", "", "kelp"); handled {
		t.Fatalf("expected consecutive word from same user to be ignored")
	}
	// Next user with 'k' word ("kelp") advances chain.
	handled, reply := sg.processWordChain(-2001, 2, "Bob", "", "kelp")
	if !handled || !strings.Contains(reply, "KELP") || !strings.Contains(reply, "<code>P</code>") {
		t.Fatalf("expected kelp to advance chain, got handled=%v reply=%q", handled, reply)
	}

	// Daily & Kudos in nil-DB unit test mode.
	d1, err := crew.ClaimDaily(context.Background(), -2001, 9001, "Tester", "")
	if err != nil || !d1.Claimed || d1.PointsAwarded <= 0 {
		t.Fatalf("expected first daily claim to succeed, got %+v err=%v", d1, err)
	}
	d2, err := crew.ClaimDaily(context.Background(), -2001, 9001, "Tester", "")
	if err != nil || d2.Claimed {
		t.Fatalf("expected second daily claim same day to be rejected, got %+v err=%v", d2, err)
	}

	if ok, _ := crew.AwardKudos(-2001, 9001, 9001, "Tester", ""); ok {
		t.Fatalf("expected self-kudos to fail")
	}
	for i := 0; i < 3; i++ {
		if ok, reason := crew.AwardKudos(-2001, 9002, 9003, "Target", ""); !ok {
			t.Fatalf("expected kudos #%d to succeed, got reason=%q", i+1, reason)
		}
	}
	if ok, _ := crew.AwardKudos(-2001, 9002, 9003, "Target", ""); ok {
		t.Fatalf("expected 4th kudos in same day to be rate-limited")
	}

	// Whisper visibility: only sender & recipient can read.
	w := sg.saveWhisper(100, "Alice", 200, "Bob", "Meet at the lighthouse")
	if alert, allowed, found := sg.readWhisper(w.id, 300); !found || allowed || !strings.Contains(alert, "Private whisper") {
		t.Fatalf("expected third party to be blocked, got found=%v allowed=%v alert=%q", found, allowed, alert)
	}
	if alert, allowed, found := sg.readWhisper(w.id, 200); !found || !allowed || !strings.Contains(alert, "Meet at the lighthouse") {
		t.Fatalf("expected recipient to read whisper, got found=%v allowed=%v alert=%q", found, allowed, alert)
	}
}
