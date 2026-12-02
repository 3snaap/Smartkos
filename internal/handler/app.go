package handler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jmoiron/sqlx"
	"golang.org/x/crypto/bcrypt"

	"smartkos/internal/config"
	"smartkos/internal/middleware"
	"smartkos/internal/model"
)

type App struct {
	DB  *sqlx.DB
	Cfg *config.Config
	Ren *Renderer
}

func redirectWithFlash(w http.ResponseWriter, r *http.Request, target, kind, msg string) {
	u, err := url.Parse(target)
	if err != nil {
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	q := u.Query()
	q.Set(kind, msg)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (a *App) LoginPage(w http.ResponseWriter, r *http.Request) {
	if u := middleware.CurrentUser(r); u != nil {
		if u.Role == "tenant" {
			http.Redirect(w, r, "/tenant", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
		}
		return
	}
	a.Ren.Render(w, r, "public/login.html", nil)
}

func (a *App) LoginPost(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.FormValue("phone"))
	password := r.FormValue("password")

	var user model.User
	err := a.DB.Get(&user, `SELECT * FROM users WHERE phone = ? AND is_active = 1 LIMIT 1`, phone)
	if err != nil {
		// Also try normalized 62/08 variants so users can type either 08... or 628...
		alt := NormalizePhone(phone)
		if strings.HasPrefix(phone, "62") {
			alt = "0" + phone[2:]
		}
		err = a.DB.Get(&user, `SELECT * FROM users WHERE phone = ? AND is_active = 1 LIMIT 1`, alt)
	}
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		redirectWithFlash(w, r, "/login", "err", "Nomor HP atau kata sandi salah.")
		return
	}

	token, expiresAt, err := middleware.CreateSession(a.DB, user.ID)
	if err != nil {
		redirectWithFlash(w, r, "/login", "err", "Gagal membuat sesi login.")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	if user.Role == "tenant" {
		http.Redirect(w, r, "/tenant", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (a *App) LogoutPost(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(middleware.SessionCookieName); err == nil {
		middleware.DeleteSession(a.DB, cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ServePrivateFile protects sensitive images (KTP, payment proofs) behind authentication & role checks.
func (a *App) ServePrivateFile(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	subDir := chi.URLParam(r, "subDir")
	filename := filepath.Base(chi.URLParam(r, "filename"))
	if subDir == "" || filename == "" || strings.Contains(subDir, "..") {
		http.NotFound(w, r)
		return
	}

	// KTP photos are strictly restricted to owner and guard.
	if subDir == "ktp" && u.Role != "owner" && u.Role != "guard" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// For tenants accessing payment proofs, ensure the proof belongs to their own invoice.
	if subDir == "proofs" && u.Role == "tenant" {
		relPath := "/files/private/proofs/" + filename
		var count int
		_ = a.DB.Get(&count, `
			SELECT COUNT(*) FROM payments p
			JOIN invoices i ON i.id = p.invoice_id
			JOIN tenants t ON t.id = i.tenant_id
			WHERE p.proof_photo_path = ? AND t.user_id = ?`, relPath, u.ID)
		if count == 0 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	fullPath := filepath.Join("uploads", "private", subDir, filename)
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, fullPath)
}

func (a *App) ViewReceipt(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	if u == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	receiptID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	var rec model.Receipt
	if err := a.DB.Get(&rec, `SELECT * FROM receipts WHERE id = ?`, receiptID); err != nil {
		http.NotFound(w, r)
		return
	}

	if u.Role == "tenant" {
		var ownerCount int
		_ = a.DB.Get(&ownerCount, `
			SELECT COUNT(*) FROM payments p
			JOIN invoices i ON i.id = p.invoice_id
			JOIN tenants t ON t.id = i.tenant_id
			WHERE p.id = ? AND t.user_id = ?`, rec.PaymentID, u.ID)
		if ownerCount == 0 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	var snap model.ReceiptSnapshot
	_ = json.Unmarshal([]byte(rec.SnapshotJSON), &snap)

	a.Ren.Render(w, r, "partials_pages/receipt.html", map[string]any{
		"Receipt":  rec,
		"Snapshot": snap,
	})
}
