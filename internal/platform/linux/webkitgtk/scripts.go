//go:build linux

package webkitgtk

import (
	"encoding/json"
	"fmt"

	"wassap-desktop/internal/browser"
)

// bridgeScript gives pages the window.chrome.webview.postMessage function the
// shared page scripts (avatar, privacy blur, webhook) are written against.
const bridgeScript = `(function () {
  var handler = window.webkit.messageHandlers.wassap;
  window.chrome = window.chrome || {};
  if (!window.chrome.webview) {
    window.chrome.webview = { postMessage: function (m) { handler.postMessage(String(m)); } };
  }
})();`

// healthProbeScript mirrors the WebView2 host's probe: a page that finished
// loading but has no content is reported as unhealthy.
const healthProbeScript = `(function () {
  var rs = document.readyState, body = document.body;
  var ok = rs !== 'complete' || (!!body && (body.childElementCount > 0 || (body.textContent || '').trim() !== ''));
  window.chrome.webview.postMessage(JSON.stringify({ kind: 'health', values: { ok: ok, readyState: rs } }));
})();`

// notificationScript mirrors the WebView2 host's Notification wrapper: titles
// carry the account label and a click is reported to the host.
func notificationScript(id browser.ProfileID, label string) string {
	encodedLabel, _ := json.Marshal(label)
	encodedID, _ := json.Marshal(string(id))
	return fmt.Sprintf(`(function () {
  var LABEL = %s, ACCOUNT_ID = %s;
  var Orig = window.Notification;
  if (typeof Orig !== 'function') { return; }
  function Wrapped(title, options) {
    var n = new Orig('[' + LABEL + '] ' + String(title), options);
    n.addEventListener('click', function () {
      window.chrome.webview.postMessage(JSON.stringify({ kind: 'notification-click', account: ACCOUNT_ID }));
    });
    return n;
  }
  Wrapped.prototype = Orig.prototype;
  Object.setPrototypeOf(Wrapped, Orig);
  Object.defineProperty(Wrapped, 'permission', { configurable: true, get: function () { return Orig.permission; } });
  Wrapped.requestPermission = function () { return Orig.requestPermission.apply(Orig, arguments); };
  window.Notification = Wrapped;
})();`, encodedLabel, encodedID)
}
