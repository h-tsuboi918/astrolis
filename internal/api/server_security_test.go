package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNoAuthRequiresExplicitLoopback(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:8080", ":8080", "[::]:8080"} {
		if _, err := New(nil, Config{Address: addr, AuthMode: "none", AllowNoAuth: true}); err == nil {
			t.Errorf("%s の認証なし起動を受理しました", addr)
		}
	}
	if _, err := New(nil, Config{Address: "127.0.0.1:8080", AuthMode: "none"}); err == nil {
		t.Fatal("明示的な許可なしで認証なし起動を受理しました")
	}
	for _, addr := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		if _, err := New(nil, Config{Address: addr, AuthMode: "none", AllowNoAuth: true}); err != nil {
			t.Errorf("%s の認証なし起動を拒否しました: %v", addr, err)
		}
	}
}

type testAuthenticator struct{}

func (testAuthenticator) Authenticate(r *http.Request) (Identity, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value != "test-session" {
		return Identity{}, errors.New("セッションが無効です")
	}
	return Identity{ID: "8d225fb5-e5d3-4fec-b50b-1b985444b862", DisplayName: "テスト利用者", CSRFToken: "test-token", CookieSession: true}, nil
}
func (testAuthenticator) Logout(*http.Request) error { return nil }

func TestCookieCSRF(t *testing.T) {
	handler, err := New(nil, Config{AuthMode: "cookie", Authenticator: testAuthenticator{}})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		if token != "" {
			r.Header.Set("X-CSRF-Token", token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		rec := request(method, "/api/v1/auth/logout", "")
		if rec.Code != http.StatusForbidden || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s の CSRF 拒否応答が不正です: %d", method, rec.Code)
		}
	}
	me := request(http.MethodGet, "/api/v1/auth/me", "")
	var body map[string]string
	if err := json.Unmarshal(me.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if me.Code != http.StatusOK || body["authMode"] != "cookie" || body["csrfToken"] != "test-token" {
		t.Fatalf("認証情報の応答が不正です: %d %v", me.Code, body)
	}
	logout := request(http.MethodPost, "/api/v1/auth/logout", body["csrfToken"])
	if logout.Code != http.StatusNoContent {
		t.Fatalf("有効な CSRF トークンを拒否しました: %d", logout.Code)
	}
}

func noAuthHandler(t *testing.T) http.Handler {
	t.Helper()
	handler, err := New(nil, Config{Address: "127.0.0.1:8080", AuthMode: "none", AllowNoAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func TestStaticHandlerDoesNotConflictWithAPI(t *testing.T) {
	static := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	handler, err := New(nil, Config{
		Address: "127.0.0.1:8080", AuthMode: "none", AllowNoAuth: true, Static: static,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/", "/assets/app.js"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusAccepted {
			t.Errorf("GET %s の静的応答 = %d, 期待値 %d", path, rec.Code, http.StatusAccepted)
		}
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST / の応答が不正です: %d %q", rec.Code, rec.Header().Get("Allow"))
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("API 応答 = %d, 期待値 %d", rec.Code, http.StatusOK)
	}
}

func TestSecurityHeadersAndRateLimit(t *testing.T) {
	handler := noAuthHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	for name, expected := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Permissions-Policy":      "camera=(), microphone=(), geolocation=(), payment=()",
		"Cache-Control":           "no-store",
	} {
		if got := rec.Header().Get(name); got != expected {
			t.Errorf("%s = %q, 期待値 %q", name, got, expected)
		}
	}
	for range 100 {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("Retry-After がありません")
			}
			return
		}
	}
	t.Fatal("レート制限が発動しませんでした")
}

type repeatByte struct{}

func (repeatByte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

const importPath = "/api/v1/workspaces/8d225fb5-e5d3-4fec-b50b-1b985444b862/snapshots/e29ced97-39a2-4ec9-af64-612e46367456/import"

func TestImportBodyLimit(t *testing.T) {
	handler := noAuthHandler(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, importPath, io.LimitReader(repeatByte{}, maxBodySize+1))
	req.Header.Set("Content-Type", "application/yaml")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("上限超過の応答が不正です: %d %s", rec.Code, rec.Body)
	}
}

func TestImportRejectsYAMLAliases(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, importPath, strings.NewReader("apiVersion: &a astrolis/v1\nkind: *a\n"))
	noAuthHandler(t).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("YAML エイリアスを拒否しませんでした: %d", rec.Code)
	}
}
