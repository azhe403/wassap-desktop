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
			"/": map[string]any{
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
					"description": "Accounts that can be selected as the sender in POST /send.",
					"operationId": "listAccounts",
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
			"/openapi.json": map[string]any{
				"get": map[string]any{
					"summary":     "OpenAPI description (JSON)",
					"operationId": "openapiJSON",
					"responses": map[string]any{
						"200": map[string]any{"description": "The OpenAPI 3.1 document"},
					},
				},
			},
			"/openapi.yaml": map[string]any{
				"get": map[string]any{
					"summary":     "OpenAPI description (YAML)",
					"description": "Same bytes as /openapi.json; JSON is valid YAML 1.2.",
					"operationId": "openapiYAML",
					"responses": map[string]any{
						"200": map[string]any{"description": "The OpenAPI 3.1 document"},
					},
				},
			},
			"/console": map[string]any{
				"get": map[string]any{
					"summary":     "Self-contained try-it page",
					"operationId": "docs",
					"responses": map[string]any{
						"200": map[string]any{"description": "HTML page"},
					},
				},
			},
			"/send": map[string]any{
				"post": map[string]any{
					"summary":     "Send a WhatsApp message",
					"description": "Opens the chat for `to` in the selected account's live WhatsApp Web session, types `text`, clicks Send, and waits for the page to confirm (up to ~10s).",
					"operationId": "sendMessage",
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

// handleDocs serves a tiny self-contained try-it page (no CDN, works offline
// against the same localhost server).
func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(docsHTML))
}

const docsHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Wassap Desktop Local Webhook</title>
<style>
body{font-family:system-ui,sans-serif;max-width:720px;margin:2rem auto;padding:0 1rem;line-height:1.5;color:#111}
code,pre{background:#f3f4f6;border-radius:.375rem}code{padding:.1rem .3rem}pre{padding:1rem;overflow:auto}
label{display:block;margin-top:.75rem;font-weight:600}input,select,textarea{width:100%;padding:.5rem;margin-top:.25rem;border:1px solid #d1d5db;border-radius:.375rem}
button{margin-top:1rem;padding:.5rem 1rem;border:0;border-radius:.375rem;background:#111827;color:#fff;cursor:pointer}
</style></head><body>
<h1>Wassap Desktop Local Webhook</h1>
<p>Send a message through the already-open WhatsApp Web session. Spec: <a href="/openapi.json">/openapi.json</a>.</p>
<form id="f">
<label>Account<select id="account" required><option value="" disabled selected>Loading accounts...</option></select></label>
<label>To (phone with country code)<input id="to" required placeholder="+6281234567890"></label>
<label>Text<textarea id="text" rows="4" required></textarea></label>
<button type="submit">Send via POST /send</button>
</form>
<pre id="out">Response will appear here.</pre>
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
    var r = await fetch('/send', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    out.textContent = r.status + ' ' + (await r.text());
  } catch (err) { out.textContent = String(err); }
});
</script>
</body></html>`
