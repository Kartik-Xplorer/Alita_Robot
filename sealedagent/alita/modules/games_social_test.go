//go:build testtools

package modules

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/divkix/Alita_Robot/alita/db/crew"
)

func TestSocialGames_DuelChainKudosDaily(t *testing.T) {
	t.Parallel()

	if resolveDuelWinner("cannon", "net") != 1 || resolveDuelWinner("cannon", "trident") != 1 ||
		resolveDuelWinner("shield", "cannon") != 1 || resolveDuelWinner("shield", "wave") != 1 ||
		resolveDuelWinner("net", "shield") != 1 || resolveDuelWinner("net", "wave") != 1 ||
		resolveDuelWinner("trident", "shield") != 1 || resolveDuelWinner("trident", "net") != 1 ||
		resolveDuelWinner("wave", "cannon") != 1 || resolveDuelWinner("wave", "trident") != 1 {
		t.Fatalf("unexpected 5-move duel RPS resolution")
	}
	if resolveDuelWinner("net", "cannon") != 2 || resolveDuelWinner("trident", "wave") != 2 || resolveDuelWinner("wave", "wave") != 0 {
		t.Fatalf("unexpected 5-move duel loss/draw resolution")
	}

	// AFK store set / lookup / clear.
	afk := newAFKStore()
	afk.set(501, "Marina", "MarinaSea", "Grabbing coffee")
	if e, _, ok := afk.getByUsername("@marinasea"); !ok || e.reason != "Grabbing coffee" {
		t.Fatalf("expected AFK lookup by username, got ok=%v entry=%+v", ok, e)
	}
	if e, _, ok := afk.clearIfSet(501); !ok || e.userID != 501 {
		t.Fatalf("expected AFK clear to succeed")
	}
	if _, _, ok := afk.getByID(501); ok {
		t.Fatalf("expected AFK to be cleared")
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

func TestShipCard_And_SocialExtraHelpers(t *testing.T) {
	t.Parallel()

	pct, coupleName, verdict := computeShipScoreAndVerdict(1001, 2002, "Synqed", "SealedAgent")
	if pct < 0 || pct > 100 || verdict == "" {
		t.Fatalf("unexpected ship result: pct=%d couple=%q verdict=%q", pct, coupleName, verdict)
	}
	// Order-independent check
	pct2, _, verdict2 := computeShipScoreAndVerdict(2002, 1001, "SealedAgent", "Synqed")
	if pct != pct2 || verdict != verdict2 {
		t.Fatalf("expected symmetric ship score/verdict, got (%d,%q) vs (%d,%q)", pct, verdict, pct2, verdict2)
	}

	pngBytes, err := renderShipPNG(
		shipPerson{ID: 1001, Name: "Synqed"},
		shipPerson{ID: 2002, Name: "SealedAgent"},
		pct, coupleName, verdict,
	)
	if err != nil {
		t.Fatalf("renderShipPNG failed: %v", err)
	}
	if len(pngBytes) < 1000 || string(pngBytes[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("expected valid PNG output, got len=%d", len(pngBytes))
	}

	// Remind duration parsing
	if d, ok := parseRemindDuration("10m"); !ok || d != 10*time.Minute {
		t.Fatalf("expected 10m, got %v ok=%v", d, ok)
	}
	if _, ok := parseRemindDuration("1s"); ok {
		t.Fatalf("expected 1s (<5s) to be rejected")
	}
	if _, ok := parseRemindDuration("48h"); ok {
		t.Fatalf("expected 48h (>24h) to be rejected")
	}

	// Birthday DD-MM parsing
	if day, month, ok := parseBirthdayArg("29-02"); !ok || day != 29 || month != 2 {
		t.Fatalf("expected 29-02 to be valid leap-compatible date, got %d-%d ok=%v", day, month, ok)
	}
	if _, _, ok := parseBirthdayArg("31-04"); ok {
		t.Fatalf("expected 31-04 to be rejected")
	}

	// Inline whisper parsing & username-based visibility
	if u, txt, ok := parseInlineWhisperQuery("@alice meet me at the reef"); !ok || u != "alice" || txt != "meet me at the reef" {
		t.Fatalf("unexpected inline whisper parse: u=%q txt=%q ok=%v", u, txt, ok)
	}
	if u, txt, ok := parseInlineWhisperQuery("bob hello"); !ok || u != "bob" || txt != "hello" {
		t.Fatalf("expected bare username inline whisper parse, got u=%q txt=%q ok=%v", u, txt, ok)
	}
	wi := defaultSocialGames.saveWhisperTarget(101, "Synqed", 0, "Alice", "@Alice", "top secret")
	if _, allowed, found := defaultSocialGames.readWhisper(wi.id, 999, "charlie"); !found || allowed {
		t.Fatalf("expected non-recipient username to be blocked")
	}
	if alert, allowed, found := defaultSocialGames.readWhisper(wi.id, 202, "alice"); !found || !allowed || !strings.Contains(alert, "top secret") {
		t.Fatalf("expected matching username (case-insensitive) to read whisper, got found=%v allowed=%v alert=%q", found, allowed, alert)
	}
}
