package webhook

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeSender struct {
	result   Result
	err      error
	got      SendRequest
	accounts []AccountOption
}

func (f *fakeSender) SendMessage(accountID, to, text string) (Result, error) {
	f.got = SendRequest{Account: accountID, To: to, Text: text}
	if f.err != nil {
		return Result{}, f.err
	}
	return f.result, nil
}

func (f *fakeSender) Accounts() []AccountOption { return f.accounts }

func postSend(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/send-message", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestHealth(t *testing.T) {
	s := NewServer(&fakeSender{}, "v1")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["service"] != "wassap-desktop-webhook" || body["version"] != "v1" {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestSendHappyPath(t *testing.T) {
	f := &fakeSender{result: Result{OK: true, Account: "acc1", To: "+62812"}}
	s := NewServer(f, "v1")
	rec := postSend(t, s, `{"account":"acc1","to":"+62812","text":"hello"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if f.got.Account != "acc1" || f.got.To != "+62812" || f.got.Text != "hello" {
		t.Fatalf("sender got %+v", f.got)
	}
}

func TestSendValidation(t *testing.T) {
	s := NewServer(&fakeSender{}, "v1")
	for _, body := range []string{
		`{"text":"hi"}`,
		`{"to":"+62812","text":"hi"}`,
		`{"account":"acc1","text":"hi"}`,
		`{"account":"acc1","to":"+62812"}`,
		`{"account":"acc1","to":"+62812","text":""}`,
		`{"account":"acc1","to":"+","text":"hi"}`,
		`not json`,
	} {
		rec := postSend(t, s, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: want 400, got %d", body, rec.Code)
		}
	}
}

func TestAccounts(t *testing.T) {
	f := &fakeSender{accounts: []AccountOption{{ID: "account-a", Name: "a01"}}}
	s := NewServer(f, "v1")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/accounts", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	var got []AccountOption
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "account-a" || got[0].Name != "a01" {
		t.Fatalf("unexpected accounts: %+v", got)
	}
}

func TestSendErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"account not found", ErrAccountNotFound, http.StatusNotFound},
		{"session not open", ErrSessionNotOpen, http.StatusServiceUnavailable},
		{"timeout", ErrSendTimeout, http.StatusGatewayTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewServer(&fakeSender{err: tc.err}, "v1")
			rec := postSend(t, s, `{"account":"acc1","to":"+62812","text":"hi"}`)
			if rec.Code != tc.want {
				t.Fatalf("want %d, got %d body=%s", tc.want, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSendPageFailureIs502(t *testing.T) {
	f := &fakeSender{result: Result{OK: false, Error: "chat result not found"}}
	s := NewServer(f, "v1")
	rec := postSend(t, s, `{"account":"acc1","to":"+62812","text":"hi"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("want 502, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSendMessageScriptEmbedsRequest(t *testing.T) {
	script := SendMessageScript("req-1", "acc1", "+62812", "hello \"x\"")
	for _, want := range []string{"req-1", "acc1", "+62812", "send-result", "postMessage"} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q", want)
		}
	}
}

func TestOpenAPIJSON(t *testing.T) {
	s := NewServer(&fakeSender{}, "v9")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("want json content type, got %q", ct)
	}
	var spec map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	if spec["openapi"] == nil {
		t.Fatalf("missing openapi field: %v", spec)
	}
	paths, _ := spec["paths"].(map[string]any)
	if _, ok := paths["/send-message"]; !ok {
		t.Fatalf("missing /send-message path: %v", paths)
	}
}

// The OpenAPI document and the chi router describe the same surface from two
// places; this test keeps them from drifting apart silently.
func TestOpenAPIDocumentsEveryRoute(t *testing.T) {
	s := NewServer(&fakeSender{}, "v9")
	raw, err := s.openAPISpecJSON()
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}

	normalize := func(p string) string {
		p = strings.TrimSuffix(p, "/")
		if p == "" {
			p = "/"
		}
		return p
	}
	documented := make(map[string]bool)
	for path, ops := range spec.Paths {
		for method := range ops {
			documented[strings.ToUpper(method)+" "+normalize(path)] = true
		}
	}
	routed := make(map[string]bool)
	for _, rt := range s.router.Routes() {
		for method := range rt.Handlers {
			if method == http.MethodOptions || method == http.MethodHead {
				continue
			}
			// GET / is the human console page and the /openapi.* routes serve
			// the document itself; none of them are API surface, so they are
			// deliberately absent from the OpenAPI document.
			if method == http.MethodGet {
				p := normalize(rt.Pattern)
				if p == "/" || p == "/openapi.json" || p == "/openapi.yaml" {
					continue
				}
			}
			routed[method+" "+normalize(rt.Pattern)] = true
			if !documented[method+" "+normalize(rt.Pattern)] {
				t.Errorf("route %s %s is served but not documented in the OpenAPI spec", method, rt.Pattern)
			}
		}
	}
	for key := range documented {
		if !routed[key] {
			t.Errorf("OpenAPI documents %s but the router does not serve it", key)
		}
	}
}

func TestConsolePage(t *testing.T) {
	s := NewServer(&fakeSender{}, "v9")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("want html content type, got %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"/send-message", "/openapi.json"} {
		if !strings.Contains(body, want) {
			t.Fatalf("docs missing %q", want)
		}
	}
}
