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
      if (!inserted) {
        // execCommand already fires the real beforeinput/input pair, so only
        // the fallback dispatches its own. Dispatching an input event with
        // data after a successful insert makes Lexical insert the text twice
        // ("hidup jokowihidup jokowi").
        el.textContent = value;
        // No beforeinput with data here: the text is already in the DOM, and a
        // data-carrying beforeinput makes Lexical insert it a second time.
        try {
          el.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText' }));
        } catch (e) {
          el.dispatchEvent(new Event('input', { bubbles: true }));
        }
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
    // document but only count visible chat-row-ish elements. The contact info
    // drawer and the conversation's message list are excluded: their list
    // items are not search results, and clicking one sends the flow off track
    // (the reported "cannot send while the target's profile is open" bug).
    // Only the message list is excluded from #main - not the whole conversation
    // panel - so a search result rendered there is still found.
    var drawer = contactInfoDrawer();
    var main = document.querySelector('#main');
    var msgList = main && main.querySelector('[data-testid="conversation-panel-messages"]');
    var cells = [];
    Array.prototype.forEach.call(
      document.querySelectorAll('[data-testid="cell-frame-container"], [role="listitem"], [role="option"]'),
      function (el) {
        if (cells.indexOf(el) >= 0 || el.offsetParent === null) return;
        if (drawer && drawer.contains(el)) return;
        if (msgList && msgList.contains(el)) return;
        cells.push(el);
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
    // Chats first: a Contacts row opens the contact info drawer, not a chat.
    function rank(el) {
      var sec = sectionOf(el);
      return sec === 'chats' ? 0 : (sec === 'contacts' ? 1 : 2);
    }
    var cells = visibleCells()
      .filter(function (el) { return sectionOf(el) !== 'messages'; })
      .sort(function (a, b) { return rank(a) - rank(b); });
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
    // A single search result is unambiguous enough to open: a saved contact
    // shows only its name, never the number. Opening is safe because the
    // opened chat is verified by phone JID/header before anything is typed.
    if (cells.length === 1) return cells[0];
    // Several candidates and no number match: never guess.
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
    // Scope to the conversation header (#main): with the contact info drawer
    // open, a document-wide 'header [title]' can return the drawer's title and
    // the wrong-chat verification reads the wrong name.
    var main = document.querySelector('#main');
    var h = null;
    if (main) {
      h = main.querySelector('[data-testid="conversation-info-header-chat-title"]')
        || main.querySelector('header [title]');
    }
    // Only widen when no drawer is open: otherwise this fallback re-admits
    // exactly the drawer title the scoping above excludes.
    if (!h && !contactInfoDrawer()) h = document.querySelector('[data-testid="conversation-info-header-chat-title"]');
    return h ? ((h.getAttribute && h.getAttribute('title')) || h.textContent || '').trim() : '';
  }
  function chatJidDigits() {
    // Message rows carry data-id="false_<phone>@c.us_<msgid>" in the open
    // conversation. That phone is the chat's real identity - stronger than
    // any visible title, which a saved contact replaces with a name.
    // Scope to #main: without it, search-result rows would be read as if they
    // were the open conversation's messages.
    var root = document.querySelector('#main');
    if (!root) return [];
    var els = root.querySelectorAll('[data-id]');
    var out = [];
    for (var i = 0; i < els.length; i++) {
      var v = els[i].getAttribute('data-id') || '';
      var m = v.match(/(\d{6,})@(?:c\.us|s\.whatsapp\.net)/);
      if (m && out.indexOf(m[1]) < 0) out.push(m[1]);
    }
    return out;
  }
  function fullClick(el) {
    // Synthetic element.click() alone often does nothing on WhatsApp rows:
    // their handlers listen to pointer/mouse events on the deepest element
    // under the cursor. Dispatch the full sequence at the row's center.
    if (!el) return false;
    try { el.scrollIntoView({ block: 'center' }); } catch (e) {}
    var r = el.getBoundingClientRect();
    if (!r || !r.width || !r.height) return false;
    var x = r.left + r.width / 2, y = r.top + r.height / 2;
    var hit = document.elementFromPoint(x, y) || el;
    var opts = { bubbles: true, cancelable: true, composed: true, view: window, clientX: x, clientY: y, button: 0, buttons: 1 };
    ['pointerdown', 'mousedown', 'pointerup', 'mouseup'].forEach(function (type) {
      try {
        var ev = type.indexOf('pointer') === 0 ? new PointerEvent(type, opts) : new MouseEvent(type, opts);
        hit.dispatchEvent(ev);
      } catch (e) {}
    });
    try { hit.click(); } catch (e) {}
    return true;
  }
  function keyEnter(el) {
    if (!el) return;
    try { el.focus(); } catch (e) {}
    ['keydown', 'keypress', 'keyup'].forEach(function (type) {
      try {
        el.dispatchEvent(new KeyboardEvent(type, { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true, cancelable: true }));
      } catch (e) {}
    });
  }
  function keyEscape(el) {
    var target = el || document.body;
    ['keydown', 'keyup'].forEach(function (type) {
      try {
        target.dispatchEvent(new KeyboardEvent(type, { key: 'Escape', code: 'Escape', keyCode: 27, which: 27, bubbles: true, cancelable: true }));
      } catch (e) {}
    });
  }
  function contactInfoDrawer() {
    return document.querySelector('[data-testid="contact-info-drawer"]')
      || document.querySelector('[data-testid="chat-info-drawer"]')
      || document.querySelector('[data-testid="drawer-right"]');
  }
  function findDrawerCloseButton() {
    var drawer = contactInfoDrawer();
    if (!drawer) return null;
    return drawer.querySelector('[data-testid="btn-close"]')
      || drawer.querySelector('[aria-label="Close"]')
      || drawer.querySelector('[title="Close"]')
      || drawer.querySelector('span[data-icon="x"]');
  }
  async function closeRightDrawer() {
    // Reported bug: sending failed while the target's contact info was open.
    // The drawer has its own list items and header, which pollute row/header
    // lookups, and it can hide the composer. Close it and wait until it is
    // really gone before touching the chat.
    if (!contactInfoDrawer()) return true;
    keyEscape(document.body);
    if (await waitFor(function () { return !contactInfoDrawer(); }, 1200, 100)) return true;
    var btn = findDrawerCloseButton();
    if (btn) fullClick(btn);
    return !!(await waitFor(function () { return !contactInfoDrawer(); }, 1500, 100));
  }
  function findMessageAction(root) {
    if (!root) return null;
    var cands = root.querySelectorAll('[data-testid*="message"], button, [role="button"]');
    for (var i = 0; i < cands.length; i++) {
      var el = cands[i];
      var label = ((el.getAttribute('aria-label') || '') + ' ' + (el.getAttribute('title') || '') + ' ' + (el.getAttribute('data-testid') || '')).toLowerCase();
      if (label.indexOf('message') >= 0 || label.indexOf('chat') >= 0) return el;
    }
    return null;
  }
  function clickRow(cell) {
    if (!cell) return;
    // Try the row-level interactive elements first, then the row itself; each
    // attempt is a full pointer sequence, not a bare click().
    var targets = [];
    var innerBtn = cell.querySelector('[role="button"]');
    if (innerBtn) targets.push(innerBtn);
    var ti = cell.querySelector('[tabindex]');
    if (ti) targets.push(ti);
    targets.push(cell);
    for (var i = 0; i < targets.length; i++) {
      if (fullClick(targets[i])) return;
    }
  }
  function findComposeInput() {
    // Scope to the conversation area: the search box can itself be a lexical
    // editor, and typing the message there instead of the composer is exactly
    // the kind of "random" failure where the send button never appears.
    // No #main means no conversation is open - fail instead of typing into the
    // search box.
    var main = document.querySelector('#main');
    if (!main) return null;
    return main.querySelector('[data-testid="chat-footer-compose-input"] [contenteditable="true"]')
      || main.querySelector('[data-testid="chat-footer-compose-input"]')
      || main.querySelector('footer div[contenteditable="true"][data-lexical-editor="true"]')
      || main.querySelector('footer [data-lexical-editor="true"]')
      || main.querySelector('footer div[contenteditable="true"]')
      || main.querySelector('div[contenteditable="true"][data-lexical-editor="true"]')
      || main.querySelector('div[class*="lexical-rich-text-input"] [contenteditable="true"]')
      || main.querySelector('[role="textbox"][aria-label*="Type a message"]')
      || main.querySelector('[data-testid="compose-box"]')
      || main.querySelector('div[contenteditable="true"][data-tab="10"]')
      || null;
  }
  function findSendButton() {
    var b = document.querySelector('button[aria-label="Send"]')
      || document.querySelector('button[title="Send"]')
      || document.querySelector('[data-testid="send"]')
      || document.querySelector('[data-testid="icon-btn-send-msg"]')
      || document.querySelector('[data-testid="send-btn"]');
    if (b) return b;
    var icon = document.querySelector('span[data-icon="send"]')
      || document.querySelector('span[data-icon="wds-ic-send-filled"]')
      || document.querySelector('[data-icon*="send"]');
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
      // Every guard below compares digit strings with indexOf; indexOf("")
      // always matches, so a digit-free target must fail here, loudly.
      if (!digits(REQ.to)) { post(false, 'to has no digits: ' + REQ.to); return; }
      // Close the contact info drawer first: an open drawer breaks row and
      // header lookups and can hide the composer.
      if (!(await closeRightDrawer())) { post(false, 'contact info drawer could not be closed'); return; }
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
      if (!input) {
        // Last resort: Enter in the search box opens the single result.
        keyEnter(findSearchInput());
        input = await waitFor(findComposeInput, 3000, 250);
      }
      if (!input) {
        // A contact row opens the contact info drawer instead of a chat; use
        // its Message action when there is one.
        var drawer = contactInfoDrawer();
        if (drawer) {
          var msgAction = findMessageAction(drawer);
          if (msgAction) {
            fullClick(msgAction);
            input = await waitFor(findComposeInput, 3000, 250);
          }
          if (!input) {
            keyEscape(document.activeElement || document.body);
            post(false, 'opened contact info instead of a chat for ' + REQ.to);
            return;
          }
        }
      }
      if (!input) { post(false, 'message input not found (url=' + location.pathname + ', title=' + document.title + ', ' + pageDiag() + ')'); return; }
      // Verify the opened conversation actually is the target before typing.
      // Strongest evidence first: the phone JID on the conversation's message
      // rows. A saved contact hides the number behind a name in the header, so
      // a header-only check would call the wrong chat "fine".
      var hdr = headerText();
      var hdrDigits = digits(hdr);
      var targetDigits = digits(REQ.to);
      var targetTail = targetDigits.length > 9 ? targetDigits.slice(-9) : targetDigits;
      var rowDigits = digits(rowTitle);
      var jids = chatJidDigits();
      var jidMatch = false;
      for (var ji = 0; ji < jids.length; ji++) {
        if (jids[ji].indexOf(targetDigits) >= 0 || jids[ji].indexOf(targetTail) >= 0) { jidMatch = true; break; }
      }
      var mismatch = false;
      var why = '';
      if (jidMatch) {
        // Strongest positive signal: the conversation's own message JIDs
        // carry the target number. A JID non-match is NOT authoritative - a
        // quoted or forwarded message can bring a foreign JID into the chat -
        // so it only matters when the header cannot vouch for the chat.
      } else if (!hdr) {
        mismatch = true;
        why = jids.length ? 'chat jid differs and header empty: ' + jids.slice(0, 3).join(',') : 'header empty';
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
      var wrote = readInput(input);
      if (!wrote.trim()) {
        // The editor ignored the first input event; one retry, then fail
        // loudly instead of searching for a send button that will never show.
        typeInto(input, REQ.text);
        await sleep(300);
        wrote = readInput(input);
      }
      if (!wrote.trim()) { post(false, 'text not applied to composer'); return; }
      var sendBtn = await waitFor(findSendButton, 2500, 200);
      if (sendBtn) {
        sendBtn.click();
      } else {
        // No send button rendered: Enter is WhatsApp's other send path.
        keyEnter(input);
      }
      var cleared = false;
      var clearedAt = 0;
      while (Date.now() < DEADLINE) {
        var inp = findComposeInput();
        if (inp && !(inp.textContent || '').trim()) {
          if (!cleared) { cleared = true; clearedAt = Date.now(); }
        } else if (inp) {
          // Composer refilled (WhatsApp restored the draft after a failed
          // send): restart the 3 s window instead of latching a stale success.
          cleared = false;
          clearedAt = 0;
        }
        if (cleared && sentConfirmed()) { post(true, ''); return; }
        // Left the composer: WhatsApp took the message. The checkmark may lag
        // (or never render); report success with the caveat instead of a 502
        // that would make automation resend and duplicate the message.
        if (cleared && Date.now() - clearedAt > 3000) { post(true, 'checkmark not observed'); return; }
        await sleep(400);
      }
      post(false, 'sent confirmation not observed (composer cleared=' + cleared + ')');
    } catch (e) {
      post(false, String((e && e.message) || e));
    }
  }
  main();
`
