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
	closeIdx := strings.Index(script, "if (!(await closeRightDrawer()))")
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
	// The guards must be defined, and they must run before a row is accepted:
	// deleting a definition while keeping the guard would make the script throw.
	for _, want := range []string{
		"var drawer = contactInfoDrawer();",
		"var msgList = main && main.querySelector('[data-testid=\"conversation-panel-messages\"]');",
		"if (drawer && drawer.contains(el)) return;",
		"if (msgList && msgList.contains(el)) return;",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
	// The old blanket #main exclusion would hide search results rendered there.
	if strings.Contains(script, "if (main && main.contains(el)) return;") {
		t.Error("visibleCells must not exclude the whole #main")
	}
	guardIdx := strings.Index(script, "if (msgList && msgList.contains(el)) return;")
	pushIdx := strings.Index(script, "cells.push(el);")
	if guardIdx < 0 || pushIdx < 0 || guardIdx > pushIdx {
		t.Error("message-list guard must run before a cell is accepted")
	}
}

func TestHeaderTextScopedToConversation(t *testing.T) {
	script := SendMessageScript("req-1", "acc1", "+62812", "hi")
	for _, want := range []string{
		`main.querySelector('[data-testid="conversation-info-header-chat-title"]')`,
		`main.querySelector('header [title]')`,
		// The document-wide fallback must stay gated on no open drawer.
		"if (!h && !contactInfoDrawer()) h = document.querySelector",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
	if strings.Contains(script, "if (!h) h = document.querySelector") {
		t.Error("header fallback must not run unconditionally (it re-admits the drawer title)")
	}
}
