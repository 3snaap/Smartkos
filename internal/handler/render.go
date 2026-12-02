package handler

import (
	"bytes"
	"database/sql"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"smartkos/internal/config"
	"smartkos/internal/middleware"
	"smartkos/internal/model"
)

type Renderer struct {
	db        *sqlx.DB
	cfg       *config.Config
	templates map[string]*template.Template
}

func NewRenderer(db *sqlx.DB, cfg *config.Config, templateDir string) (*Renderer, error) {
	funcMap := template.FuncMap{
		"rupiah":      formatRupiah,
		"dateID":      formatDateID,
		"dateTimeID":  formatDateTimeID,
		"dateInput":   formatDateInput,
		"statusLabel": statusLabel,
		"statusBadge": statusBadge,
		"channelName": channelLabel,
		"waLink":      buildWALink,
		"splitLines":  splitLines,
		"splitComma":  splitComma,
		"add":         func(a, b int64) int64 { return a + b },
		"sub":         func(a, b int64) int64 { return a - b },
		"int64":       func(a int) int64 { return int64(a) },
		"inc":         func(a int) int { return a + 1 },
		"eqStr":       func(a, b string) bool { return a == b },
		"nullStr":     func(s sql.NullString) string { return s.String },
		"nullTime": func(t sql.NullTime) string {
			if !t.Valid {
				return "-"
			}
			return t.Time.Format("02 Jan 2006 15:04")
		},
	}

	layoutPath := filepath.Join(templateDir, "layouts", "base.html")
	partials, err := filepath.Glob(filepath.Join(templateDir, "partials", "*.html"))
	if err != nil {
		return nil, err
	}

	pages := make(map[string]*template.Template)
	err = filepath.Walk(templateDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || !strings.HasSuffix(path, ".html") {
			return nil
		}
		rel, err := filepath.Rel(templateDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "layouts/") || strings.HasPrefix(rel, "partials/") {
			return nil
		}

		files := []string{layoutPath}
		files = append(files, partials...)
		files = append(files, path)

		tmpl, err := template.New(filepath.Base(layoutPath)).Funcs(funcMap).ParseFiles(files...)
		if err != nil {
			return fmt.Errorf("parse template %s: %w", rel, err)
		}
		pages[rel] = tmpl
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &Renderer{
		db:        db,
		cfg:       cfg,
		templates: pages,
	}, nil
}

func (ren *Renderer) Render(w http.ResponseWriter, r *http.Request, page string, data map[string]any) {
	tmpl, ok := ren.templates[page]
	if !ok {
		http.Error(w, "Template tidak ditemukan: "+page, http.StatusInternalServerError)
		return
	}

	if data == nil {
		data = map[string]any{}
	}

	var setting model.KosSetting
	_ = ren.db.Get(&setting, "SELECT * FROM kos_settings ORDER BY id ASC LIMIT 1")
	if setting.KosName == "" {
		setting.KosName = ren.cfg.AppName
	}

	data["Settings"] = setting
	data["User"] = middleware.CurrentUser(r)
	data["CurrentPath"] = r.URL.Path
	data["FlashSuccess"] = r.URL.Query().Get("ok")
	data["FlashError"] = r.URL.Query().Get("err")

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "base", data); err != nil {
		http.Error(w, "Gagal render halaman: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (ren *Renderer) RenderStandalone(w http.ResponseWriter, r *http.Request, page string, blockName string, data map[string]any) {
	tmpl, ok := ren.templates[page]
	if !ok {
		http.Error(w, "Template tidak ditemukan: "+page, http.StatusInternalServerError)
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	var setting model.KosSetting
	_ = ren.db.Get(&setting, "SELECT * FROM kos_settings ORDER BY id ASC LIMIT 1")
	data["Settings"] = setting
	data["User"] = middleware.CurrentUser(r)

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, blockName, data); err != nil {
		http.Error(w, "Gagal render halaman: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func formatRupiah(amount int64) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := strconv.FormatInt(amount, 10)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	res := "Rp " + strings.Join(parts, ".")
	if neg {
		return "-" + res
	}
	return res
}

func formatDateID(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	months := []string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
	return fmt.Sprintf("%02d %s %d", t.Day(), months[t.Month()], t.Year())
}

func formatDateTimeID(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return fmt.Sprintf("%s %02d:%02d", formatDateID(t), t.Hour(), t.Minute())
}

func formatDateInput(t time.Time) string {
	if t.IsZero() {
		return time.Now().Format("2006-01-02")
	}
	return t.Format("2006-01-02")
}

func statusLabel(s string) string {
	labels := map[string]string{
		"available":            "Tersedia",
		"occupied":             "Terisi",
		"maintenance":          "Perbaikan",
		"pending":              "Menunggu",
		"confirmed":            "Dikonfirmasi",
		"cancelled":            "Dibatalkan",
		"converted":            "Sudah Check-in",
		"unpaid":               "Belum Bayar",
		"waiting_verification": "Cek Bukti",
		"partial":              "Cicilan",
		"paid":                 "Lunas",
		"overdue":              "Terlambat",
		"verified":             "Terverifikasi",
		"rejected":             "Ditolak",
		"masuk":                "Masuk",
		"diproses":             "Diproses",
		"selesai":              "Selesai",
		"held":                 "Ditahan",
		"refunded":             "Dikembalikan",
		"deducted":             "Dipotong",
		"none":                 "Tidak Ada",
		"reported":             "Dilaporkan",
		"approved":             "Disetujui",
		"checked_out":          "Sudah Pulang",
		"repair":               "Perbaikan",
		"electricity":          "Listrik",
		"water":                "Air",
		"wifi":                 "Wi-Fi",
		"cleaning":             "Kebersihan",
		"other":                "Lainnya",
	}
	if v, ok := labels[s]; ok {
		return v
	}
	return s
}

func statusBadge(s string) string {
	badges := map[string]string{
		"available":            "bg-emerald-100 text-emerald-800",
		"occupied":             "bg-slate-100 text-slate-700",
		"maintenance":          "bg-amber-100 text-amber-800",
		"pending":              "bg-amber-100 text-amber-800",
		"confirmed":            "bg-emerald-100 text-emerald-800",
		"cancelled":            "bg-rose-100 text-rose-700",
		"converted":            "bg-blue-100 text-blue-800",
		"unpaid":               "bg-amber-100 text-amber-800",
		"waiting_verification": "bg-sky-100 text-sky-800",
		"partial":              "bg-indigo-100 text-indigo-800",
		"paid":                 "bg-emerald-100 text-emerald-800",
		"overdue":              "bg-rose-100 text-rose-800",
		"verified":             "bg-emerald-100 text-emerald-800",
		"rejected":             "bg-rose-100 text-rose-800",
		"masuk":                "bg-rose-100 text-rose-800",
		"diproses":             "bg-amber-100 text-amber-800",
		"selesai":              "bg-emerald-100 text-emerald-800",
	}
	if v, ok := badges[s]; ok {
		return v
	}
	return "bg-slate-100 text-slate-700"
}

func channelLabel(c string) string {
	switch c {
	case "cash_guard":
		return "Tunai (Penjaga)"
	case "manual_transfer":
		return "Transfer / QRIS"
	case "payment_gateway":
		return "Pembayaran Web Otomatis"
	default:
		return c
	}
}

func NormalizePhone(phone string) string {
	p := strings.TrimSpace(phone)
	p = strings.ReplaceAll(p, " ", "")
	p = strings.ReplaceAll(p, "-", "")
	p = strings.ReplaceAll(p, "+", "")
	if strings.HasPrefix(p, "0") {
		return "62" + p[1:]
	}
	return p
}

func buildWALink(phone, text string) string {
	p := NormalizePhone(phone)
	return fmt.Sprintf("https://wa.me/%s?text=%s", p, url.QueryEscape(text))
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func splitComma(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if t := strings.TrimSpace(item); t != "" {
			out = append(out, t)
		}
	}
	return out
}
