package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"smartkos/internal/model"
)

type contextKey string

const userContextKey contextKey = "current_user"
const SessionCookieName = "smartkos_session"

func GenerateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func CreateSession(db *sqlx.DB, userID int64) (string, time.Time, error) {
	token, err := GenerateToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt := time.Now().Add(30 * 24 * time.Hour)
	_, err = db.Exec(`INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)`, token, userID, expiresAt)
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

func DeleteSession(db *sqlx.DB, token string) {
	if token != "" {
		_, _ = db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
	}
}

func LoadUser(db *sqlx.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(SessionCookieName)
			if err != nil || cookie.Value == "" {
				next.ServeHTTP(w, r)
				return
			}

			var user model.User
			err = db.Get(&user, `
				SELECT u.id, u.name, u.phone, u.password_hash, u.role, u.is_active, u.created_at, u.updated_at
				FROM sessions s
				JOIN users u ON u.id = s.user_id
				WHERE s.token = ? AND s.expires_at > NOW() AND u.is_active = 1
				LIMIT 1`, cookie.Value)
			if err == nil {
				ctx := context.WithValue(r.Context(), userContextKey, &user)
				r = r.WithContext(ctx)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func CurrentUser(r *http.Request) *model.User {
	val := r.Context().Value(userContextKey)
	if val == nil {
		return nil
	}
	u, _ := val.(*model.User)
	return u
}

func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if CurrentUser(r) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequireRoles(roles ...string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(roles))
	for _, role := range roles {
		allowed[role] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := CurrentUser(r)
			if u == nil {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			if !allowed[u.Role] {
				http.Error(w, "Akses ditolak: Anda tidak memiliki izin untuk halaman ini.", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	return r.RemoteAddr
}

func RecordAudit(db *sqlx.DB, userID *int64, action, entityType string, entityID int64, summary, ip string) {
	_, _ = db.Exec(`
		INSERT INTO audit_logs (user_id, action, entity_type, entity_id, summary, ip_address)
		VALUES (?, ?, ?, ?, ?, ?)`,
		userID, action, entityType, entityID, summary, ip,
	)
}
