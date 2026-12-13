package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	sessionCookie         = "__Host-astrolis_session"
	contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
)

type Identity struct {
	ID             string
	DisplayName    string
	CSRFToken      string
	CookieSession  bool
	WorkspaceRoles map[string]string
}

type Authenticator interface {
	Authenticate(*http.Request) (Identity, error)
	Logout(*http.Request) error
}

type Config struct {
	Address       string
	AuthMode      string
	AllowNoAuth   bool
	Static        http.Handler
	Authenticator Authenticator
}

func (c Config) Validate() error {
	switch c.AuthMode {
	case "none":
		host, _, err := net.SplitHostPort(c.Address)
		if err != nil || !c.AllowNoAuth || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
			return errors.New("認証なしでの起動にはループバックアドレスと ASTROLIS_DEV_ALLOW_NOAUTH=true が必要です")
		}
	case "cookie", "iap", "oidc", "api_token":
		if c.Authenticator == nil {
			return errors.New("認証方式に対応する認証機構を設定してください")
		}
	default:
		return errors.New("有効な認証方式を設定してください")
	}
	return nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type identityKey struct{}

func identity(r *http.Request) Identity {
	return r.Context().Value(identityKey{}).(Identity)
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func (s *server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := Identity{ID: "00000000-0000-0000-0000-000000000000", DisplayName: "開発ユーザー"}
		if s.config.AuthMode != "none" {
			var err error
			who, err = s.config.Authenticator.Authenticate(r)
			if err != nil || who.ID == "" {
				problem(w, http.StatusUnauthorized, "認証が必要です", "有効な認証情報を提示してください。")
				return
			}
			if !s.principals.allow(who.ID, time.Now()) {
				rateLimited(w)
				return
			}
			_, cookieErr := r.Cookie(sessionCookie)
			if (who.CookieSession || cookieErr == nil) && !safeMethod(r.Method) &&
				(who.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(who.CSRFToken), []byte(r.Header.Get("X-CSRF-Token"))) != 1) {
				problem(w, http.StatusForbidden, "操作が拒否されました", "有効な CSRF トークンが必要です。")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, who)))
	})
}

type bucket struct {
	tokens float64
	last   time.Time
}

type limiter struct {
	mu        sync.Mutex
	clients   map[string]bucket
	lastSweep time.Time
}

func (l *limiter) allow(key string, now time.Time) bool {
	const refillPerSecond = 10
	const capacity = 60
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.clients == nil {
		l.clients = make(map[string]bucket)
	}
	if now.Sub(l.lastSweep) >= time.Minute {
		for id, entry := range l.clients {
			if now.Sub(entry.last) >= time.Minute {
				delete(l.clients, id)
			}
		}
		l.lastSweep = now
	}
	entry, exists := l.clients[key]
	if !exists {
		if len(l.clients) >= 10000 {
			return false
		}
		entry = bucket{tokens: capacity, last: now}
	}
	entry.tokens = min(capacity, entry.tokens+now.Sub(entry.last).Seconds()*refillPerSecond)
	entry.last = now
	allowed := entry.tokens >= 1
	if allowed {
		entry.tokens--
	}
	l.clients[key] = entry
	return allowed
}

func rateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	problem(w, http.StatusTooManyRequests, "要求が多すぎます", "時間をおいてから再試行してください。")
}

func (s *server) limitIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		if !s.addresses.allow(host, time.Now()) {
			rateLimited(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}
