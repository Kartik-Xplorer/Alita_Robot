//go:build testtools

package modules

import (
	"strings"
	"testing"
	"time"
)

func TestSealMagic_All20RepliesDefined(t *testing.T) {
	t.Parallel()

	if len(sealSummonReplies) != 20 {
		t.Fatalf("expected 20 seal summon replies, got %d", len(sealSummonReplies))
	}
	seen := make(map[string]bool)
	for i, r := range sealSummonReplies {
		if strings.TrimSpace(r) == "" {
			t.Fatalf("reply %d is empty", i)
		}
		if seen[r] {
			t.Fatalf("duplicate reply at index %d", i)
		}
		seen[r] = true
	}
}

func TestSealMagic_StandaloneDetection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input     string
		wantCount int
		wantOK    bool
	}{
		{"🦭", 1, true},
		{"  🦭  ", 1, true},
		{"🦭\uFE0F", 1, true},
		{"🦭🦭", 2, true},
		{"🦭 🦭 🦭", 3, true},
		{"hello 🦭", 0, false},
		{"🦭 hi", 0, false},
		{"🌊", 0, false},
		{"", 0, false},
	}

	for _, tc := range cases {
		gotCount, gotOK := countStandaloneSeals(tc.input)
		if gotCount != tc.wantCount || gotOK != tc.wantOK {
			t.Errorf("countStandaloneSeals(%q) = (%d, %v), want (%d, %v)", tc.input, gotCount, gotOK, tc.wantCount, tc.wantOK)
		}
	}
}

func TestSealMagic_RepeatPreventionAndRandomSelection(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	state := newSealMagicState()
	state.userCooldown = 0
	state.groupCooldown = 0
	state.legendaryChance = 0
	state.rareEventChance = 0
	state.nowFunc = func() time.Time { return now }

	prevIdx := -1
	for i := 0; i < 40; i++ {
		rec := state.recordTriggerTime(-1001, 42)
		idx := state.nextNormalReplyIdx(rec)
		if idx == prevIdx {
			t.Fatalf("iteration %d repeated reply index %d", i, idx)
		}
		prevIdx = idx
	}
}

func TestSealMagic_CooldownsAndGroupIsolation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	state := newSealMagicState()
	state.userCooldown = 3 * time.Minute
	state.groupCooldown = 30 * time.Second
	state.legendaryChance = 0
	state.rareEventChance = 0
	state.nowFunc = func() time.Time { return now }

	// First discovery in group 1 works immediately.
	reply, ok := state.buildSealSummonResponse(-1001, 10, "Alice")
	if !ok || reply == "" {
		t.Fatalf("expected first summon to succeed")
	}

	// Second summon by another user within group cooldown is blocked.
	if _, ok := state.buildSealSummonResponse(-1001, 20, "Bob"); ok {
		t.Fatalf("expected group cooldown to block second user")
	}

	// Same time in a different group works immediately.
	if _, ok := state.buildSealSummonResponse(-1002, 20, "Bob"); !ok {
		t.Fatalf("expected different group to be unaffected by group 1 cooldown")
	}

	// After group cooldown (40s), user 20 can trigger in group 1, but user 10 is still on user cooldown.
	now = now.Add(40 * time.Second)
	if _, ok := state.buildSealSummonResponse(-1001, 10, "Alice"); ok {
		t.Fatalf("expected user cooldown to still block user 10")
	}
	if _, ok := state.buildSealSummonResponse(-1001, 20, "Bob"); !ok {
		t.Fatalf("expected user 20 to succeed after group cooldown")
	}

	// After user cooldown (4m), user 10 can trigger again.
	now = now.Add(4 * time.Minute)
	if _, ok := state.buildSealSummonResponse(-1001, 10, "Alice"); !ok {
		t.Fatalf("expected user 10 to succeed after user cooldown")
	}
}

func TestSealMagic_LegendaryAndRareEvents(t *testing.T) {
	t.Parallel()

	state := newSealMagicState()
	state.userCooldown = 0
	state.groupCooldown = 0
	state.legendaryChance = 100
	state.rareEventChance = 40
	state.randIntN = func(n int) int { return 0 } // always roll 0

	reply, ok := state.buildSealSummonResponse(-1001, 99, "Captain")
	if !ok || !strings.Contains(reply, "LEGENDARY DISCOVERY!") {
		t.Fatalf("expected legendary golden seal reply, got %q", reply)
	}

	summary := state.getSecretsSummary(-1001, 99)
	if !strings.Contains(summary, "Rare discoveries: 1") {
		t.Fatalf("expected Rare discoveries: 1 in summary, got %q", summary)
	}
	if !strings.Contains(summary, "Titles discovered: 1") {
		t.Fatalf("expected Titles discovered: 1 in summary, got %q", summary)
	}
}

func TestSealMagic_MultiSealAndOtherEmojis(t *testing.T) {
	t.Parallel()

	state := newSealMagicState()
	state.userCooldown = 0
	state.groupCooldown = 0

	waddle, ok := state.buildMultiSealResponse(-1001, 55, 3)
	if !ok || !strings.Contains(waddle, "THE WADDLE COUNCIL HAS ASSEMBLED!") || !strings.Contains(waddle, "3 seals") {
		t.Fatalf("unexpected multi-seal response: %q (ok=%v)", waddle, ok)
	}

	for emoji, wantSubstr := range map[string]string{
		"🌊": "300% more splash",
		"🐙": "multitasking machine",
		"🐚": "buy more fish",
		"🐟": "refuses to elaborate",
		"🦈": "It's just Dave",
	} {
		got, ok := state.buildEmojiResponse(-1001, 55, emoji)
		if !ok || !strings.Contains(got, wantSubstr) {
			t.Fatalf("emoji %s response = (%q, %v), want substring %q", emoji, got, ok, wantSubstr)
		}
	}

	if _, ok := state.buildEmojiResponse(-1001, 55, "hello 🌊"); ok {
		t.Fatalf("expected non-standalone emoji message not to trigger")
	}
}
