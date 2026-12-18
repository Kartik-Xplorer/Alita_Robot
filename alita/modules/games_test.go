//go:build testtools

package modules

import (
	"strings"
	"testing"
)

func TestWordlist_SealWordTargetsAreValid5Letters(t *testing.T) {
	t.Parallel()

	for _, w := range sealWordTargets {
		if len(w) != 5 {
			t.Fatalf("sealWordTargets entry %q has length %d, want 5", w, len(w))
		}
		if !isValidEnglishWord(w) {
			t.Fatalf("sealWordTargets entry %q not in validWordsMap", w)
		}
	}
	for _, extra := range []string{"clips", "seals", "whales", "dolphins", "splashing"} {
		if !isValidEnglishWord(extra) {
			t.Fatalf("expected common English word %q to be valid", extra)
		}
	}
}

func TestLetterTide_FirstWordSetsAnchorAndDifficultyScales(t *testing.T) {
	t.Parallel()

	m := newGamesManager()
	g := &letterTideGame{
		chatID:    -1001,
		hostID:    1,
		phase:     ltPlaying,
		players:   []gamePlayer{{id: 1, name: "Alice"}, {id: 2, name: "Bob"}},
		round:     1,
		usedWords: make(map[string]bool),
	}
	m.letterTides[-1001] = g

	// Non-turn user (Bob) is ignored.
	if handled, _, _ := m.processLetterTideWord(-1001, 2, "shark"); handled {
		t.Fatalf("expected non-turn player to be ignored")
	}

	// Player 1 (Alice) sets anchor letter 's' with "shark".
	handled, editText, winMsg := m.processLetterTideWord(-1001, 1, "shark")
	if !handled || winMsg != "" || !strings.Contains(editText, "<code>S</code>") {
		t.Fatalf("expected anchor letter S to lock, got handled=%v edit=%q win=%q", handled, editText, winMsg)
	}

	// Player 2 (Bob) sends wrong starting letter -> eliminated, Alice wins!
	handled, _, winMsg = m.processLetterTideWord(-1001, 2, "whale")
	if !handled || !strings.Contains(winMsg, "Alice") {
		t.Fatalf("expected Alice to win after Bob's wrong-letter word, got handled=%v win=%q", handled, winMsg)
	}

	// Verify difficulty escalation across rounds.
	l1, t1 := letterTideDifficulty(1)
	l3, t3 := letterTideDifficulty(3)
	l5, t5 := letterTideDifficulty(5)
	l7, t7 := letterTideDifficulty(7)
	if !(l1 < l3 && l3 < l5 && l5 < l7) {
		t.Fatalf("expected min word length to increase: %d, %d, %d, %d", l1, l3, l5, l7)
	}
	if !(t1 > t3 && t3 > t5 && t5 > t7) {
		t.Fatalf("expected turn timer to decrease: %d, %d, %d, %d", t1, t3, t5, t7)
	}
}

func TestSealWord_EvaluateGuessAndModes(t *testing.T) {
	t.Parallel()

	if got := evaluateSealWordGuess("whale", "whale"); got != "🟩🟩🟩🟩🟩" {
		t.Fatalf("exact match = %q, want 🟩🟩🟩🟩🟩", got)
	}
	if got := evaluateSealWordGuess("earth", "whale"); got != "🟨🟨⬛⬛🟨" {
		t.Fatalf("partial match = %q, want 🟨🟨⬛⬛🟨", got)
	}

	m := newGamesManager()
	// Solo mode: only user 10 can guess, unlimited guesses, counts guesses taken.
	m.sealWords[-1002] = &sealWordGame{
		chatID:  -1002,
		hostID:  10,
		mode:    swSolo,
		allowed: map[int64]string{10: "Alice"},
		target:  "whale",
	}
	if handled, _, _ := m.processSealWordGuess(-1002, 20, "Bob", "coral"); handled {
		t.Fatalf("expected solo SealWord to ignore other users")
	}
	// Make 7 guesses before solving on guess #8 (verifies unlimited guesses).
	for _, g := range []string{"clips", "seals", "coral", "shark", "pearl", "tides", "waves"} {
		res := m.processSealWordInput(-1002, 10, "Alice", g)
		if !res.accepted || res.solved || !strings.Contains(res.boardText, "Last word:") {
			t.Fatalf("expected guess %q to be accepted with verdict, got %+v", g, res)
		}
	}
	// Repeat guess gives explicit feedback.
	dupRes := m.processSealWordInput(-1002, 10, "Alice", "clips")
	if dupRes.accepted || !strings.Contains(dupRes.rejectReason, "already guessed") {
		t.Fatalf("expected duplicate guess feedback, got %+v", dupRes)
	}
	// Unknown 5-letter word gives explicit feedback.
	badRes := m.processSealWordInput(-1002, 10, "Alice", "xyzzy")
	if badRes.accepted || !strings.Contains(badRes.rejectReason, "English word list") {
		t.Fatalf("expected unknown 5-letter word feedback, got %+v", badRes)
	}
	// Normal non-5-letter chat is ignored silently.
	chatRes := m.processSealWordInput(-1002, 10, "Alice", "hi")
	if chatRes.accepted || chatRes.rejectReason != "" {
		t.Fatalf("expected normal non-5-letter message to be ignored, got %+v", chatRes)
	}

	handled, _, doneMsg := m.processSealWordGuess(-1002, 10, "Alice", "whale")
	if !handled || !strings.Contains(doneMsg, "8 guesses") {
		t.Fatalf("expected Alice to solve solo SealWord in 8 guesses, got handled=%v done=%q", handled, doneMsg)
	}

	// Give up reveals the secret word.
	m.sealWords[-1004] = &sealWordGame{
		chatID:    -1004,
		hostID:    10,
		messageID: 55,
		mode:      swSolo,
		allowed:   map[int64]string{10: "Alice"},
		target:    "pearl",
	}
	_ = m.processSealWordInput(-1004, 10, "Alice", "seals")
	endText, endMsgID, ok := m.giveUpSealWord(-1004)
	if !ok || endMsgID != 55 || !strings.Contains(endText, "PEARL") {
		t.Fatalf("expected giveUpSealWord to reveal PEARL, got ok=%v msgID=%d text=%q", ok, endMsgID, endText)
	}

	// Few-players mode: user 10 and 20 allowed, user 30 ignored.
	m.sealWords[-1003] = &sealWordGame{
		chatID:  -1003,
		hostID:  10,
		mode:    swFew,
		allowed: map[int64]string{10: "Alice", 20: "Bob"},
		target:  "shark",
	}
	if handled, _, _ := m.processSealWordGuess(-1003, 30, "Eve", "coral"); handled {
		t.Fatalf("expected non-invited user to be ignored in few-players mode")
	}
	if handled, _, _ := m.processSealWordGuess(-1003, 20, "Bob", "coral"); !handled {
		t.Fatalf("expected invited user Bob to be allowed in few-players mode")
	}
}
