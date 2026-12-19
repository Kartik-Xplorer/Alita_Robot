//go:build testtools

package modules

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

func TestIsGroupCommandMessage(t *testing.T) {
	t.Parallel()

	group := &gotgbot.Chat{Id: -1001, Type: "supergroup"}
	priv := &gotgbot.Chat{Id: 123, Type: "private"}

	if !isGroupCommandMessage(&gotgbot.Message{Text: "/help"}, group) {
		t.Fatalf("expected /help in supergroup to match")
	}
	if !isGroupCommandMessage(&gotgbot.Message{Text: "  /ban @user"}, group) {
		t.Fatalf("expected trimmed command in supergroup to match")
	}
	if isGroupCommandMessage(&gotgbot.Message{Text: "hello"}, group) {
		t.Fatalf("expected plain text not to match")
	}
	if isGroupCommandMessage(&gotgbot.Message{Text: "/"}, group) {
		t.Fatalf("expected bare slash not to match")
	}
	if isGroupCommandMessage(&gotgbot.Message{Text: "/help"}, priv) {
		t.Fatalf("expected private chat command not to match")
	}
}
