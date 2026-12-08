package api

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/store"
)

const (
	sessionTTL        = 30 * 24 * time.Hour
	minPasswordLength = 10
	maxPasswordLength = 256
	loginMaxFails     = 10
	loginWindow       = 15 * time.Minute
	// csrfHeader must be present on every state-changing /api/v1 request.
	// Browsers do not send custom headers cross-site without a CORS
	// preflight, which pingbot never allows.
	csrfHeader = "X-Pingbot"
)

// pbkdf2Iterations follows the OWASP 2023 guidance for PBKDF2-HMAC-SHA256.
// Tests lower it.
var pbkdf2Iterations = 600_000

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, 32)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iterations, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func checkPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 || iter > 10_000_000 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash keeps login timing the same for unknown usernames.
var dummyHash = sync.OnceValue(func() string {
	h, _ := hashPassword("pingbot-dummy-password")
	return h
})

func validatePassword(p string) error {
	if len([]rune(p)) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	if len(p) > maxPasswordLength {
		return fmt.Errorf("password is too long")
	}
	return nil
}

func validateUsername(u string) error {
	if !usernameRe.MatchString(u) {
		return errors.New("username: 1-64 characters, letters, digits and . _ @ - only")
	}
	return nil
}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// --- sessions ---

func (s *Server) sessionToken(r *http.Request) string {
	c, err := r.Cookie(s.cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) currentUser(r *http.Request) (store.User, bool) {
	tok := s.sessionToken(r)
	if tok == "" || len(tok) > 128 {
		return store.User{}, false
	}
	u, err := s.db.SessionUser(hashToken(tok), time.Now())
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			slog.Error("session lookup failed", "error", err)
		}
		return store.User{}, false
	}
	return u, true
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	tok := randomToken(32)
	expires := time.Now().Add(sessionTTL)
	if err := s.db.CreateSession(hashToken(tok), userID, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName,
		Value:    tok,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}

func (s *Server) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// isHTTPS: a forwarded proto can only make the cookie stricter, so it is
// honoured even without trust_proxy.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// requireUser guards an /api/v1 handler with a session and the CSRF header.
func (s *Server) requireUser(next func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.csrfOK(r) {
			writeError(w, http.StatusForbidden, "missing "+csrfHeader+" header")
			return
		}
		u, ok := s.currentUser(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		next(w, r, u)
	}
}

func (s *Server) csrfOK(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return r.Header.Get(csrfHeader) == "1"
}

// --- client IP and login rate limiting ---

func (s *Server) clientIP(r *http.Request) string {
	if s.opts.TrustProxy {
		// The proxy appends the address it saw; the rightmost entry is the
		// only one a client cannot forge.
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
		if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	m      map[string]*limitEntry
}

type limitEntry struct {
	fails int
	reset time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, now: time.Now, m: map[string]*limitEntry{}}
}

// blocked reports whether key is over the limit and for how long.
func (l *limiter) blocked(key string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.m[key]
	now := l.now()
	if e == nil || now.After(e.reset) {
		return 0, false
	}
	if e.fails >= l.max {
		return e.reset.Sub(now), true
	}
	return 0, false
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.m) > 10_000 {
		for k, e := range l.m {
			if now.After(e.reset) {
				delete(l.m, k)
			}
		}
	}
	e := l.m[key]
	if e == nil || now.After(e.reset) {
		e = &limitEntry{reset: now.Add(l.window)}
		l.m[key] = e
	}
	e.fails++
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

// rateLimited checks the IP and the username buckets. The username bucket
// slows down guessing one account from many addresses.
func (s *Server) rateLimited(w http.ResponseWriter, keys ...string) bool {
	for _, k := range keys {
		if wait, ok := s.limit.blocked(k); ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeError(w, http.StatusTooManyRequests, "too many attempts, try again later")
			return true
		}
	}
	return false
}
