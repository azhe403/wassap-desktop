package webhook

import (
	"strings"
	"testing"
)

// The injected script is plain JS in a Go string; these tests pin the
// structural guards that the contact-info-drawer bug fix relies on (the
// WhatsApp DOM itself cannot run in Go tests).

func TestSendMessageScriptClosesDrawerBeforeSearch(t *testing.T) {
	script := SendMessageScript("req-1", "acc1", "+62812", "hi")
	closeIdx := strings.Index(script, "await closeRightDrawer();")
	searchIdx := strings.Index(script, "waitFor(findSearchInput")
	if closeIdx < 0 {
		t.Fatal("script must close the contact info drawer before sending")
	}
	if searchIdx < 0 || closeIdx > searchIdx {
		t.Fatal("drawer must be closed before the search box is used")
	}
	for _, want := range []string{
		`data-testid="contact-info-drawer"`,
		`data-testid="chat-info-drawer"`,
		`data-testid="drawer-right"`,
		"keyEscape(document.body)",
		"findDrawerCloseButton",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
}

func TestVisibleCellsExcludesDrawerAndConversation(t *testing.T) {
	script := SendMessageScript("req-1", "acc1", "+62812", "hi")
	for _, want := range []string{
		"if (drawer && drawer.contains(el)) return;",
		"if (main && main.contains(el)) return;",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
}

func TestHeaderTextScopedToConversation(t *testing.T) {
	script := SendMessageScript("req-1", "acc1", "+62812", "hi")
	for _, want := range []string{
		`main.querySelector('[data-testid="conversation-info-header-chat-title"]')`,
		`main.querySelector('header [title]')`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
}
