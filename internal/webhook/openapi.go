package webhook

import (
	"encoding/json"
	"net/http"
)

// handleOpenAPIJSON serves the machine-readable OpenAPI description.
func (s *Server) handleOpenAPIJSON(w http.ResponseWriter, r *http.Request) {
	b, err := s.openAPISpecJSON()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, Result{OK: false, Error: err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(b)
}

// handleOpenAPIYAML serves the same spec as YAML. JSON is a subset of YAML
// 1.2, so the bytes are valid YAML as-is.
func (s *Server) handleOpenAPIYAML(w http.ResponseWriter, r *http.Request) {
	b, err := s.openAPISpecJSON()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, Result{OK: false, Error: err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(b)
}

func (s *Server) openAPISpecJSON() ([]byte, error) {
	resultRef := map[string]any{"$ref": "#/components/schemas/Result"}
	jsonContent := func(schema map[string]any) map[string]any {
		return map[string]any{"application/json": map[string]any{"schema": schema}}
	}
	resp := func(description string, schema map[string]any) map[string]any {
		return map[string]any{"description": description, "content": jsonContent(schema)}
	}
	spec := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Wassap Desktop Local Webhook",
			"description": "Send a WhatsApp message through the already-logged-in Wassap Desktop session. Localhost only; the target account session must be open.",
			"version":     s.version,
		},
		"servers": []any{map[string]any{"url": "/", "description": "This Wassap Desktop process"}},
		"paths": map[string]any{
			"/health": map[string]any{
				"get": map[string]any{
					"summary":     "Health check",
					"operationId": "health",
					"responses": map[string]any{
						"200": resp("OK", map[string]any{"$ref": "#/components/schemas/HealthResponse"}),
					},
				},
			},
			"/accounts": map[string]any{
				"get": map[string]any{
					"summary":     "List accounts",
					"description": "Accounts that can be selected as the sender in POST /send-message.",
					"operationId": "accounts",
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Configured accounts",
							"content": jsonContent(map[string]any{
								"type":  "array",
								"items": map[string]any{"$ref": "#/components/schemas/AccountOption"},
							}),
						},
					},
				},
			},
			"/send-message": map[string]any{
				"post": map[string]any{
					"summary":     "Send a WhatsApp message",
					"description": "Opens the chat for `to` in the selected account's live WhatsApp Web session, types `text`, clicks Send, and waits for the page to confirm (up to ~10s).",
					"operationId": "send-message",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema":  map[string]any{"$ref": "#/components/schemas/SendRequest"},
								"example": map[string]any{"account": "account-a", "to": "+6281234567890", "text": "hello from webhook"},
							},
						},
					},
					"responses": map[string]any{
						"200": resp("Message sent", resultRef),
						"400": resp("Missing/invalid account, to or text, or malformed JSON", resultRef),
						"404": resp("Account not found", resultRef),
						"502": resp("WhatsApp Web reported a send failure", resultRef),
						"503": resp("Target session is not open", resultRef),
						"504": resp("Timed out waiting for the page to confirm the send", resultRef),
					},
				},
			},
		},
		"components": map[string]any{
			"schemas": map[string]any{
				"SendRequest": map[string]any{
					"type":     "object",
					"required": []string{"account", "to", "text"},
					"properties": map[string]any{
						"account": map[string]any{"type": "string", "description": "Account id to send from (see GET /accounts). Required."},
						"to":      map[string]any{"type": "string", "description": "Recipient phone number with country code.", "example": "+6281234567890"},
						"text":    map[string]any{"type": "string", "description": "Message text (non-empty)."},
					},
				},
				"AccountOption": map[string]any{
					"type":     "object",
					"required": []string{"id", "name"},
					"properties": map[string]any{
						"id":   map[string]any{"type": "string"},
						"name": map[string]any{"type": "string"},
					},
				},
				"Result": map[string]any{
					"type":     "object",
					"required": []string{"ok"},
					"properties": map[string]any{
						"ok":      map[string]any{"type": "boolean"},
						"account": map[string]any{"type": "string"},
						"to":      map[string]any{"type": "string"},
						"sentAt":  map[string]any{"type": "string", "format": "date-time"},
						"error":   map[string]any{"type": "string"},
					},
				},
				"HealthResponse": map[string]any{
					"type":     "object",
					"required": []string{"ok", "service", "version"},
					"properties": map[string]any{
						"ok":      map[string]any{"type": "boolean"},
						"service": map[string]any{"type": "string"},
						"version": map[string]any{"type": "string"},
					},
				},
			},
		},
	}
	return json.MarshalIndent(spec, "", "  ")
}

// handleConsole serves the try-it console at the server root: a tiny
// self-contained page (no CDN, works offline). It is deliberately not part of
// the OpenAPI document - it is the human UI, not the API.
func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(consoleHTML))
}

const consoleHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Wassap Desktop Local Webhook</title>
<style>
:root{--bg:#fff;--fg:#111;--muted:#f3f4f6;--border:#e5e7eb;--side:#fafafa;--accent:#111827;--accent-fg:#fff;--field:#fff}
:root[data-theme="dark"]{--bg:#111b21;--fg:#e9edef;--muted:#202c33;--border:#2a3942;--side:#0b141a;--accent:#00a884;--accent-fg:#0b141a;--field:#202c33}
*{box-sizing:border-box}
body{margin:0;font-family:system-ui,sans-serif;line-height:1.5;color:var(--fg);background:var(--bg)}
.layout{display:flex;min-height:100vh}
.sidebar{width:220px;flex:none;border-right:1px solid var(--border);background:var(--side);padding:1rem}
.brand{font-weight:700;margin-bottom:1rem}
.nav-item{display:block;width:100%;text-align:left;font:inherit;padding:.5rem .75rem;border:0;background:none;border-radius:.375rem;color:var(--fg);text-decoration:none;margin-bottom:.25rem;cursor:pointer}
.nav-item.active{background:var(--accent);color:var(--accent-fg)}
#theme-toggle{margin-top:1.5rem}
main{flex:1;padding:2rem;max-width:760px}
main.wide{max-width:none}
code,pre{background:var(--muted);border-radius:.375rem}code{padding:.1rem .3rem}pre{padding:1rem;overflow:auto}
label{display:block;margin-top:.75rem;font-weight:600}
input,select,textarea{width:100%;padding:.5rem;margin-top:.25rem;border:1px solid var(--border);border-radius:.375rem;background:var(--field);color:var(--fg)}
button{margin-top:1rem;padding:.5rem 1rem;border:0;border-radius:.375rem;background:var(--accent);color:var(--accent-fg);cursor:pointer}
@media (max-width:640px){.layout{display:block}.sidebar{width:auto;border-right:0;border-bottom:1px solid var(--border)}}
</style>
<script>
try {
  var savedTheme = localStorage.getItem('console-theme');
  var systemDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
  document.documentElement.setAttribute('data-theme', savedTheme || (systemDark ? 'dark' : 'light'));
} catch (e) {}
</script>
</head><body>
<div class="layout">
<aside class="sidebar">
<div class="brand">Wassap Webhook</div>
<nav>
<a class="nav-item active" href="#send" data-view="send">Send Message</a>
<a class="nav-item" href="#reference" data-view="reference">API Reference</a>
<a class="nav-item" href="/openapi.json" target="_blank" rel="noopener">OpenAPI Spec</a>
</nav>
<button type="button" id="theme-toggle" class="nav-item">Dark mode</button>
</aside>
<main>
<section id="view-send">
<h1>Send Message</h1>
<p>Send a message through the already-open WhatsApp Web session.</p>
<form id="f">
<label>Account<select id="account" required><option value="" disabled selected>Loading accounts...</option></select></label>
<label>To (phone with country code)<input id="to" required placeholder="+6281234567890"></label>
<label>Text<textarea id="text" rows="4" required></textarea></label>
<button type="submit">Send via POST /send-message</button>
</form>
<pre id="out">Response will appear here.</pre>
</section>
<section id="view-reference" style="display: none">
<h1>API Reference</h1>
<div id="scalar-app"></div>
</section>
</main>
</div>
<script>
async function loadAccounts() {
  var sel = document.getElementById('account');
  try {
    var r = await fetch('/accounts');
    var list = await r.json();
    sel.innerHTML = '';
    if (!Array.isArray(list) || list.length === 0) {
      var o = document.createElement('option');
      o.value = ''; o.disabled = true; o.textContent = 'No accounts configured';
      sel.appendChild(o);
      return;
    }
    list.forEach(function (a) {
      var opt = document.createElement('option');
      opt.value = a.id;
      opt.textContent = a.name ? (a.name + ' (' + a.id + ')') : a.id;
      sel.appendChild(opt);
    });
  } catch (err) {
    sel.innerHTML = '<option value="" disabled selected>Failed to load accounts</option>';
  }
}
loadAccounts();
document.getElementById('f').addEventListener('submit', async function (e) {
  e.preventDefault();
  var out = document.getElementById('out');
  var body = {
    account: document.getElementById('account').value,
    to: document.getElementById('to').value.trim(),
    text: document.getElementById('text').value
  };
  out.textContent = 'Sending...';
  try {
    var r = await fetch('/send-message', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    out.textContent = r.status + ' ' + (await r.text());
  } catch (err) { out.textContent = String(err); }
});

// --- View switching + embedded Scalar API reference ---------------------
var views = {
  send: document.getElementById('view-send'),
  reference: document.getElementById('view-reference')
};
var mainEl = document.querySelector('main');
var scalarStarted = false;

async function showReference() {
  if (scalarStarted) return;
  scalarStarted = true;
  var app = document.getElementById('scalar-app');
  app.textContent = 'Loading API reference...';
  try {
    // Offline by design: render the locally served spec instead of loading a
    // remote viewer, so the console works with no internet.
    var r = await fetch('/openapi.json');
    var spec = await r.json();
    var pre = document.createElement('pre');
    pre.textContent = JSON.stringify(spec, null, 2);
    app.innerHTML = '';
    app.appendChild(pre);
  } catch (err) {
    scalarStarted = false;
    app.innerHTML = '<p>Could not load the spec. Read it directly: <a href="/openapi.json">/openapi.json</a></p>';
  }
}

document.querySelectorAll('.nav-item[data-view]').forEach(function (item) {
  item.addEventListener('click', function (e) {
    e.preventDefault();
    var view = item.getAttribute('data-view');
    Object.keys(views).forEach(function (k) {
      if (views[k]) views[k].style.display = k === view ? '' : 'none';
    });
    document.querySelectorAll('.nav-item[data-view]').forEach(function (n) {
      n.classList.toggle('active', n === item);
    });
    if (mainEl) mainEl.classList.toggle('wide', view === 'reference');
    if (view === 'reference') showReference();
  });
});

// --- Theme toggle ---------------------------------------------------------
var themeToggle = document.getElementById('theme-toggle');
function isDark() { return document.documentElement.getAttribute('data-theme') === 'dark'; }
function syncThemeLabel() {
  if (themeToggle) themeToggle.textContent = isDark() ? 'Light mode' : 'Dark mode';
}
syncThemeLabel();
if (themeToggle) {
  themeToggle.addEventListener('click', function () {
    var next = isDark() ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    try { localStorage.setItem('console-theme', next); } catch (e) {}
    syncThemeLabel();
  });
}
</script>
</body></html>`
