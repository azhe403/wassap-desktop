package webhook

import "encoding/json"

// SendMessageScript builds the page-side script that sends one text message in
// the already-open WhatsApp Web session and posts the outcome back to Go via
// chrome.webview.postMessage as {kind:"send-result", values:{id, ok, error}}.
//
// All WhatsApp Web DOM selectors live here so a WhatsApp markup change is a
// one-file fix.
func SendMessageScript(requestID, accountID, to, text string) string {
	req, _ := json.Marshal(map[string]string{
		"id":      requestID,
		"account": accountID,
		"to":      to,
		"text":    text,
	})
	return "(function () {\n" +
		"  var REQ = " + string(req) + ";\n" +
		sendMessageJS +
		"})();"
}

const sendMessageJS = `
  var __done = false;
  function post(ok, error) {
    if (__done) return;
    __done = true;
    try {
      window.chrome.webview.postMessage(JSON.stringify({
        kind: 'send-result',
        account: REQ.account,
        values: { id: REQ.id, ok: !!ok, error: error || '', chat: headerText() }
      }));
    } catch (e) {}
  }
  function sleep(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
  // Overall page deadline, safely under the Go side's 10s wait: the script
  // must always report back (or give up) instead of still typing/clicking
  // after the HTTP caller has already timed out.
  var DEADLINE = Date.now() + 9000;
  function remainingMs(extra) {
    var r = DEADLINE - Date.now();
    if (r < 0) r = 0;
    return extra && extra < r ? extra : r;
  }
  async function waitFor(fn, timeoutMs, stepMs) {
    timeoutMs = remainingMs(timeoutMs);
    var start = Date.now();
    var step = stepMs || 250;
    while (Date.now() - start < timeoutMs) {
      var v = null;
      try { v = fn(); } catch (e) {}
      if (v) return v;
      await sleep(step);
    }
    return null;
  }
  function digits(s) { return (s || '').replace(/\D/g, ''); }
  function targetTailOf() {
    var d = digits(REQ.to);
    return d.length > 9 ? d.slice(-9) : d;
  }
  function resolveEditable(el) {
    if (!el) return null;
    if (el.isContentEditable) return el;
    var ce = el.closest ? el.closest('[contenteditable="true"]') : null;
    return ce || el;
  }
  function typeInto(rawEl, value) {
    var el = resolveEditable(rawEl);
    if (!el) return false;
    try { el.focus(); } catch (e) {}
    if (el.isContentEditable || el.getAttribute && el.getAttribute('contenteditable') === 'true') {
      try {
        var sel = window.getSelection();
        if (sel) {
          var range = document.createRange();
          range.selectNodeContents(el);
          sel.removeAllRanges();
          sel.addRange(range);
        }
      } catch (e) {}
      var inserted = false;
      try { inserted = document.execCommand('insertText', false, value); } catch (e) {}
      if (!inserted) { el.textContent = value; }
      try {
        el.dispatchEvent(new InputEvent('input', { bubbles: true, data: value, inputType: 'insertText' }));
      } catch (e) {
        el.dispatchEvent(new Event('input', { bubbles: true }));
      }
      return true;
    }
    try {
      var proto = el.tagName === 'TEXTAREA' ? window.HTMLTextAreaElement.prototype : window.HTMLInputElement.prototype;
      var desc = Object.getOwnPropertyDescriptor(proto, 'value');
      if (desc && desc.set) { desc.set.call(el, value); } else { el.value = value; }
    } catch (e) { el.value = value; }
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    return true;
  }
  function findSearchInput() {
    var c = document.querySelector('[data-testid="chat-list-search-container"]');
    if (c) {
      var inner = c.querySelector('input, [contenteditable="true"]');
      if (inner) return inner;
    }
    return document.querySelector('div[contenteditable="true"][data-tab="3"]')
      || document.querySelector('[aria-label*="Search"][contenteditable="true"]')
      || document.querySelector('input[placeholder*="Search"]')
      || document.querySelector('input[aria-label*="Search"]')
      || document.querySelector('#side [contenteditable="true"]')
      || document.querySelector('#side input')
      || document.querySelector('input[type="text"]')
      || null;
  }
  function readInput(rawEl) {
    var el = resolveEditable(rawEl);
    if (!el) return '';
    if (el.isContentEditable || (el.getAttribute && el.getAttribute('contenteditable') === 'true')) {
      return el.textContent || '';
    }
    return el.value || '';
  }
  function clearInput(rawEl) {
    var el = resolveEditable(rawEl);
    if (!el) return;
    try { el.focus(); } catch (e) {}
    if (el.isContentEditable || (el.getAttribute && el.getAttribute('contenteditable') === 'true')) {
      try {
        var sel = window.getSelection();
        var range = document.createRange();
        range.selectNodeContents(el);
        sel.removeAllRanges();
        sel.addRange(range);
        document.execCommand('delete', false, null);
      } catch (e) { el.textContent = ''; }
      try { el.dispatchEvent(new Event('input', { bubbles: true })); } catch (e) {}
      return;
    }
    try {
      var proto = el.tagName === 'TEXTAREA' ? window.HTMLTextAreaElement.prototype : window.HTMLInputElement.prototype;
      var desc = Object.getOwnPropertyDescriptor(proto, 'value');
      if (desc && desc.set) { desc.set.call(el, ''); } else { el.value = ''; }
    } catch (e) { el.value = ''; }
    el.dispatchEvent(new Event('input', { bubbles: true }));
  }
  function phoneTextOf(cell) {
    // Match only against the row's phone/title area, never the whole row:
    // the last-message preview can contain digit sequences that would
    // otherwise false-match the target number and send to the wrong chat.
    var parts = [];
    var pn = cell.querySelector('[data-testid="cell-phone-number"]');
    if (pn && pn.textContent) parts.push(pn.textContent);
    var titled = cell.querySelectorAll('[title]');
    for (var i = 0; i < titled.length && i < 3; i++) {
      parts.push(titled[i].getAttribute('title') || '');
    }
    return parts.join(' ');
  }
  function visibleCells() {
    // Search results do not always stay inside #pane-side, so scan the whole
    // document but only count visible chat-row-ish elements.
    var cells = [];
    Array.prototype.forEach.call(
      document.querySelectorAll('[data-testid="cell-frame-container"], [role="listitem"], [role="option"]'),
      function (el) {
        if (cells.indexOf(el) < 0 && el.offsetParent !== null) cells.push(el);
      }
    );
    return cells;
  }
  function sectionOf(cell) {
    // WhatsApp search groups results under headers ("Chats", "Contacts",
    // "Messages", ...). A row under "Messages" is a message whose TEXT matched
    // the number, not the chat with that number - clicking it opens the
    // sender's chat, which is how a message once went to the wrong person.
    var pane = document.querySelector('#pane-side');
    if (!pane || !pane.contains(cell)) return '';
    var headers = ['chats', 'contacts', 'messages', 'groups', 'channels', 'status', 'communities'];
    var all = pane.querySelectorAll('*');
    var last = '';
    for (var i = 0; i < all.length; i++) {
      var e = all[i];
      if (e === cell || (e.contains && e.contains(cell))) break;
      if (e.children.length === 0) {
        var t = (e.textContent || '').trim().toLowerCase();
        if (headers.indexOf(t) >= 0) last = t;
      }
    }
    return last;
  }
  function rowTitleOf(cell) {
    if (!cell) return '';
    var titled = cell.querySelector('[title]');
    if (titled) return (titled.getAttribute('title') || '').trim();
    var pn = cell.querySelector('[data-testid="cell-phone-number"]');
    return pn ? (pn.textContent || '').trim() : '';
  }
  function findResultRow() {
    var phoneDigits = digits(REQ.to);
    var tail = phoneDigits.length > 9 ? phoneDigits.slice(-9) : phoneDigits;
    var cells = visibleCells().filter(function (el) { return sectionOf(el) !== 'messages'; });
    var i;
    if (phoneDigits) {
      for (i = 0; i < cells.length; i++) {
        if (digits(phoneTextOf(cells[i])).indexOf(phoneDigits) >= 0) return cells[i];
      }
    }
    if (tail) {
      for (i = 0; i < cells.length; i++) {
        if (digits(phoneTextOf(cells[i])).indexOf(tail) >= 0) return cells[i];
      }
    }
    // No number match: never guess. A blind click here is what sent a
    // message to an unrelated chat.
    return null;
  }
  function rowDiag() {
    try {
      var cells = visibleCells();
      var out = [];
      for (var i = 0; i < cells.length && i < 4; i++) {
        out.push('"' + (cells[i].textContent || '').replace(/\s+/g, ' ').trim().slice(0, 50)
          + '" phone=' + digits(phoneTextOf(cells[i])).slice(0, 20));
      }
      return 'cells=' + cells.length + ' [' + out.join(' ; ') + ']';
    } catch (e) { return 'diag-err=' + e; }
  }
  function headerText() {
    var h = document.querySelector('[data-testid="conversation-info-header-chat-title"]')
      || document.querySelector('header [title]');
    return h ? ((h.getAttribute && h.getAttribute('title')) || h.textContent || '').trim() : '';
  }
  function clickRow(cell) {
    if (!cell) return;
    // WhatsApp's row handler lives on a row-level interactive element; the
    // phone-number span inside it has no handler, so never click that first.
    var target = cell.querySelector('[role="button"]')
      || cell.querySelector('[tabindex="-1"], [tabindex="0"]')
      || cell.querySelector('[data-testid="cell-frame-container"]')
      || cell;
    try { target.click(); } catch (e) {}
  }
  function findComposeInput() {
    // Spec-declared selector first, then the current WhatsApp editors.
    return document.querySelector('[data-testid="chat-footer-compose-input"] [contenteditable="true"]')
      || document.querySelector('[data-testid="chat-footer-compose-input"]')
      || document.querySelector('div[contenteditable="true"][data-lexical-editor="true"]')
      || document.querySelector('[data-lexical-editor="true"][contenteditable="true"]')
      || document.querySelector('[data-lexical-editor="true"]')
      || document.querySelector('div[class*="lexical-rich-text-input"] [contenteditable="true"]')
      || document.querySelector('div[class*="lexical-rich-text-input"]')
      || document.querySelector('[role="textbox"][aria-label*="Type a message"]')
      || document.querySelector('footer [data-lexical-editor="true"]')
      || document.querySelector('footer div[contenteditable="true"]')
      || document.querySelector('[data-testid="compose-box"]')
      || document.querySelector('div[contenteditable="true"][data-tab="10"]')
      || null;
  }
  function findSendButton() {
    var b = document.querySelector('button[aria-label="Send"]')
      || document.querySelector('[data-testid="icon-btn-send-msg"]')
      || document.querySelector('[data-testid="send-btn"]');
    if (b) return b;
    var icon = document.querySelector('span[data-icon="send"]');
    if (icon) {
      return (icon.closest && (icon.closest('button') || icon.closest('[role="button"]'))) || icon.parentElement;
    }
    return null;
  }
  function normalizeMsg(s) {
    // WhatsApp renders markdown (*bold*, _italic_) without the markers, so
    // compare on the rendered text, not the raw composed string.
    return (s || '').replace(/[*_~\x60]/g, '').replace(/\s+/g, ' ').trim();
  }
  function sentConfirmed() {
    // Success means the message left the composer AND its own bubble shows a
    // sent checkmark. Only the NEWEST bubble carrying our text may decide: an
    // older checked bubble with the same text would otherwise report success
    // while the new message is still pending (offline).
    var want = normalizeMsg(REQ.text).slice(0, 24);
    if (!want) return false;
    var rows = document.querySelectorAll('.message-out, [data-testid="msg-container"].message-out');
    for (var i = rows.length - 1; i >= 0; i--) {
      var row = rows[i];
      if (normalizeMsg(row.textContent).indexOf(want) < 0) continue;
      return !!row.querySelector('[data-icon="msg-check"], [data-icon="msg-dblcheck"], [data-icon="msg-dblcheck-ack"]');
    }
    return false;
  }
  function pageDiag() {
    try {
      var header = document.querySelector('[data-testid="conversation-info-header-chat-title"]');
      var lex = document.querySelectorAll('[data-lexical-editor="true"]').length;
      var eds = document.querySelectorAll('[contenteditable="true"]');
      var samples = [];
      for (var i = 0; i < eds.length && i < 4; i++) {
        var e = eds[i];
        var cls = (e.className && typeof e.className === 'string') ? e.className.slice(0, 40) : '-';
        samples.push((e.tagName || '') + ' testid=' + (e.getAttribute('data-testid') || '-')
          + ' aria=' + (e.getAttribute('aria-label') || '-')
          + ' cls=' + cls);
      }
      return 'header=' + (header ? (header.textContent || '').trim().slice(0, 40) : 'none')
        + ' lexical=' + lex
        + ' editables=' + eds.length
        + ' [' + samples.join(' | ') + ']';
    } catch (e) { return 'diag-err=' + e; }
  }
  async function main() {
    try {
      var search = await waitFor(findSearchInput, 8000, 300);
      if (!search) { post(false, 'search input not found'); return; }
      // Click first: on some WhatsApp versions the search box only becomes an
      // editable input (or opens the search panel) after it is clicked.
      try { search.click(); } catch (e) {}
      try { search.focus(); } catch (e) {}
      await sleep(400);
      search = findSearchInput() || search;
      clearInput(search);
      typeInto(search, REQ.to);
      await sleep(400);
      var applied = readInput(search);
      if (digits(applied).indexOf(digits(REQ.to)) < 0 && digits(applied).indexOf(targetTailOf()) < 0) {
        // The text did not stick (React-controlled editor ignored the synthetic
        // input). One retry, then fail loudly instead of scanning the plain
        // chat list as if it were search results.
        clearInput(search);
        typeInto(search, REQ.to);
        await sleep(400);
        applied = readInput(search);
        if (digits(applied).indexOf(digits(REQ.to)) < 0 && digits(applied).indexOf(targetTailOf()) < 0) {
          post(false, 'search text not applied (wrote="' + applied.slice(0, 30) + '", want="' + REQ.to + '")');
          return;
        }
      }
      var row = await waitFor(findResultRow, 8000, 300);
      if (!row) {
        clearInput(findSearchInput());
        post(false, 'chat result not found for ' + REQ.to + ' (' + rowDiag() + ')');
        return;
      }
      // The first click sometimes lands before the row is fully interactive;
      // retry a couple of times while waiting for the composer to appear.
      var rowTitle = rowTitleOf(row);
      var input = null;
      for (var attempt = 0; attempt < 3 && !input; attempt++) {
        clickRow(attempt === 0 ? row : findResultRow());
        input = await waitFor(findComposeInput, 3000, 250);
      }
      if (!input) { post(false, 'message input not found (url=' + location.pathname + ', title=' + document.title + ', ' + pageDiag() + ')'); return; }
      // Verify the opened conversation actually is the target before typing.
      // A number in the header must match; a name-only header must agree with
      // the row that was clicked (or the row itself carried the number).
      var hdr = headerText();
      var hdrDigits = digits(hdr);
      var targetDigits = digits(REQ.to);
      var targetTail = targetDigits.length > 9 ? targetDigits.slice(-9) : targetDigits;
      var rowDigits = digits(rowTitle);
      var mismatch = false;
      var why = '';
      if (!hdr) {
        mismatch = true;
        why = 'header empty';
      } else if (hdrDigits) {
        if (targetDigits && hdrDigits.indexOf(targetDigits) < 0 && hdrDigits.indexOf(targetTail) < 0) {
          mismatch = true;
          why = 'header number differs';
        }
      } else if (!(rowDigits && (rowDigits.indexOf(targetDigits) >= 0 || rowDigits.indexOf(targetTail) >= 0))) {
        var h = hdr.toLowerCase(), rt = rowTitle.toLowerCase();
        if (!rt || (h.indexOf(rt) < 0 && rt.indexOf(h) < 0)) {
          mismatch = true;
          why = 'header does not match clicked row';
        }
      }
      if (mismatch) {
        post(false, 'wrong chat opened (' + why + '): header="' + hdr.slice(0, 40) + '" row="' + rowTitle.slice(0, 40) + '" for ' + REQ.to);
        return;
      }
      typeInto(input, REQ.text);
      await sleep(300);
      var sendBtn = await waitFor(findSendButton, 3000, 200);
      if (!sendBtn) { post(false, 'send button not found'); return; }
      sendBtn.click();
      var cleared = false;
      while (Date.now() < DEADLINE) {
        var inp = findComposeInput();
        if (inp && !(inp.textContent || '').trim()) cleared = true;
        if (cleared && sentConfirmed()) { post(true, ''); return; }
        await sleep(400);
      }
      post(false, 'sent confirmation not observed (composer cleared=' + cleared + ')');
    } catch (e) {
      post(false, String((e && e.message) || e));
    }
  }
  main();
`
