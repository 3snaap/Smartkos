package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"smartkos/internal/middleware"
	"smartkos/internal/model"
	"smartkos/internal/service"
)

func (a *App) AdminTicketsAndAnnouncements(w http.ResponseWriter, r *http.Request) {
	var tickets []model.MaintenanceTicket
	_ = a.DB.Select(&tickets, `
		SELECT m.*, r.room_number, t.full_name AS tenant_name
		FROM maintenance_tickets m
		JOIN rooms r ON r.id = m.room_id
		LEFT JOIN tenants t ON t.id = m.tenant_id
		ORDER BY CASE WHEN m.status = 'masuk' THEN 0 WHEN m.status = 'diproses' THEN 1 ELSE 2 END, m.created_at DESC`)

	var announcements []model.Announcement
	_ = a.DB.Select(&announcements, `
		SELECT a.*, u.name AS created_by_name
		FROM announcements a
		JOIN users u ON u.id = a.created_by_user_id
		ORDER BY a.is_pinned DESC, a.published_at DESC LIMIT 30`)

	var rooms []model.Room
	_ = a.DB.Select(&rooms, `SELECT * FROM rooms ORDER BY room_number ASC`)

	a.Ren.Render(w, r, "admin/tickets.html", map[string]any{
		"Tickets":       tickets,
		"Announcements": announcements,
		"Rooms":         rooms,
	})
}

func (a *App) AdminUpdateTicket(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	ticketID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20)

	status := r.FormValue("status")
	if status != "masuk" && status != "diproses" && status != "selesai" {
		status = "diproses"
	}
	adminNotes := strings.TrimSpace(r.FormValue("admin_notes"))
	repairCost, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("repair_cost")), 10, 64)

	var ticket model.MaintenanceTicket
	if err := a.DB.Get(&ticket, `SELECT * FROM maintenance_tickets WHERE id = ?`, ticketID); err != nil {
		redirectWithFlash(w, r, "/admin/tickets", "err", "Aduan tidak ditemukan.")
		return
	}

	resolvedPhoto := ticket.ResolvedPhotoPath
	if p, err := SaveUploadedImage(r, "resolved_photo", "tickets", false, a.Cfg.MaxUploadMB); err == nil && p != "" {
		resolvedPhoto = p
	}

	var expenseID any = nil
	if ticket.ExpenseID.Valid {
		expenseID = ticket.ExpenseID.Int64
	}
	if repairCost > 0 && !ticket.ExpenseID.Valid {
		res, err := a.DB.Exec(`
			INSERT INTO expenses (room_id, category, description, amount, expense_date, recorded_by_user_id)
			VALUES (?, 'repair', ?, ?, CURDATE(), ?)`,
			ticket.RoomID, "Perbaikan: "+ticket.Title, repairCost, u.ID)
		if err == nil {
			eid, _ := res.LastInsertId()
			expenseID = eid
		}
	}

	_, _ = a.DB.Exec(`
		UPDATE maintenance_tickets SET status = ?, admin_notes = ?, resolved_photo_path = ?, expense_id = ?
		WHERE id = ?`, status, adminNotes, resolvedPhoto, expenseID, ticketID)

	middleware.RecordAudit(a.DB, &u.ID, "update_ticket", "maintenance_ticket", ticketID, "Update aduan menjadi "+status, middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/tickets", "ok", "Status aduan kerusakan diperbarui.")
}

func (a *App) AdminCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("content"))
	category := r.FormValue("category")
	if category != "info" && category != "maintenance" && category != "rules" {
		category = "info"
	}
	isPinned := r.FormValue("is_pinned") == "1"

	if title == "" || content == "" {
		redirectWithFlash(w, r, "/admin/tickets", "err", "Judul dan isi pengumuman wajib diisi.")
		return
	}

	res, err := a.DB.Exec(`
		INSERT INTO announcements (title, content, category, is_pinned, created_by_user_id, published_at)
		VALUES (?, ?, ?, ?, ?, NOW())`, title, content, category, isPinned, u.ID)
	if err == nil {
		aid, _ := res.LastInsertId()
		middleware.RecordAudit(a.DB, &u.ID, "create_announcement", "announcement", aid, "Pasang pengumuman: "+title, middleware.ClientIP(r))
	}
	redirectWithFlash(w, r, "/admin/tickets", "ok", "Pengumuman berhasil diterbitkan.")
}

func (a *App) AdminExpenses(w http.ResponseWriter, r *http.Request) {
	var expenses []model.Expense
	_ = a.DB.Select(&expenses, `
		SELECT e.*, r.room_number, u.name AS recorded_by_name
		FROM expenses e
		LEFT JOIN rooms r ON r.id = e.room_id
		JOIN users u ON u.id = e.recorded_by_user_id
		ORDER BY e.expense_date DESC, e.id DESC LIMIT 50`)

	var rooms []model.Room
	_ = a.DB.Select(&rooms, `SELECT * FROM rooms ORDER BY room_number ASC`)

	a.Ren.Render(w, r, "admin/expenses.html", map[string]any{
		"Expenses": expenses,
		"Rooms":    rooms,
		"Today":    time.Now().Format("2006-01-02"),
	})
}

func (a *App) AdminCreateExpense(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	_ = r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20)

	category := r.FormValue("category")
	desc := strings.TrimSpace(r.FormValue("description"))
	amount, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("amount")), 10, 64)
	dateStr := strings.TrimSpace(r.FormValue("expense_date"))
	roomIDVal, _ := strconv.ParseInt(r.FormValue("room_id"), 10, 64)
	var roomID any = nil
	if roomIDVal > 0 {
		roomID = roomIDVal
	}

	if desc == "" || amount <= 0 || dateStr == "" {
		redirectWithFlash(w, r, "/admin/expenses", "err", "Keterangan, nominal, dan tanggal pengeluaran wajib diisi.")
		return
	}
	notaPath, _ := SaveUploadedImage(r, "receipt_photo", "expenses", false, a.Cfg.MaxUploadMB)

	res, err := a.DB.Exec(`
		INSERT INTO expenses (room_id, category, description, amount, receipt_photo_path, expense_date, recorded_by_user_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		roomID, category, desc, amount, notaPath, dateStr, u.ID)
	if err == nil {
		eid, _ := res.LastInsertId()
		middleware.RecordAudit(a.DB, &u.ID, "create_expense", "expense", eid, fmt.Sprintf("Catat pengeluaran %s (%d)", desc, amount), middleware.ClientIP(r))
	}
	redirectWithFlash(w, r, "/admin/expenses", "ok", "Pengeluaran berhasil dicatat.")
}

func (a *App) AdminFinanceReport(w http.ResponseWriter, r *http.Request) {
	monthParam := r.URL.Query().Get("month")
	now := time.Now()
	refMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	if monthParam != "" {
		if parsed, err := time.Parse("2006-01", monthParam); err == nil {
			refMonth = parsed
		}
	}
	monthEnd := refMonth.AddDate(0, 1, -1)

	summary, _ := service.GetFinanceSummary(a.DB, refMonth, monthEnd)

	var expenses []model.Expense
	_ = a.DB.Select(&expenses, `
		SELECT e.*, r.room_number, u.name AS recorded_by_name
		FROM expenses e
		LEFT JOIN rooms r ON r.id = e.room_id
		JOIN users u ON u.id = e.recorded_by_user_id
		WHERE e.expense_date BETWEEN ? AND ?
		ORDER BY e.expense_date DESC`,
		refMonth.Format("2006-01-02"), monthEnd.Format("2006-01-02"))

	var auditLogs []model.AuditLog
	_ = a.DB.Select(&auditLogs, `
		SELECT l.*, u.name AS user_name
		FROM audit_logs l
		LEFT JOIN users u ON u.id = l.user_id
		ORDER BY l.created_at DESC LIMIT 30`)

	var waLogs []model.WhatsAppLog
	_ = a.DB.Select(&waLogs, `SELECT * FROM whatsapp_logs ORDER BY sent_at DESC LIMIT 20`)

	var guards []model.User
	_ = a.DB.Select(&guards, `SELECT * FROM users WHERE role IN ('owner','guard') ORDER BY role ASC, name ASC`)

	a.Ren.Render(w, r, "admin/finance.html", map[string]any{
		"Summary":     summary,
		"MonthValue":  refMonth.Format("2006-01"),
		"Expenses":    expenses,
		"AuditLogs":   auditLogs,
		"WALogs":      waLogs,
		"StaffUsers":  guards,
	})
}

func (a *App) AdminFinanceExportCSV(w http.ResponseWriter, r *http.Request) {
	monthParam := r.URL.Query().Get("month")
	now := time.Now()
	refMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	if monthParam != "" {
		if parsed, err := time.Parse("2006-01", monthParam); err == nil {
			refMonth = parsed
		}
	}
	monthEnd := refMonth.AddDate(0, 1, -1)

	csvBytes, err := service.ExportFinanceCSV(a.DB, refMonth, monthEnd)
	if err != nil {
		http.Error(w, "Gagal export CSV", http.StatusInternalServerError)
		return
	}

	filename := fmt.Sprintf("laporan-kos-%s.csv", refMonth.Format("2006-01"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	_, _ = w.Write(csvBytes)
}

func (a *App) AdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	_ = r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20)

	kosName := strings.TrimSpace(r.FormValue("kos_name"))
	address := strings.TrimSpace(r.FormValue("address"))
	adminWA := strings.TrimSpace(r.FormValue("admin_whatsapp"))
	bankName := strings.TrimSpace(r.FormValue("bank_name"))
	bankAcc := strings.TrimSpace(r.FormValue("bank_account_number"))
	bankHolder := strings.TrimSpace(r.FormValue("bank_account_holder"))
	lateFee, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("late_fee_per_day")), 10, 64)
	graceDays, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("late_fee_grace_days")))
	rules := strings.TrimSpace(r.FormValue("kos_rules"))

	_, _ = a.DB.Exec(`
		UPDATE kos_settings SET kos_name = ?, address = ?, admin_whatsapp = ?,
		bank_name = ?, bank_account_number = ?, bank_account_holder = ?,
		late_fee_per_day = ?, late_fee_grace_days = ?, kos_rules = ?`,
		kosName, address, adminWA, bankName, bankAcc, bankHolder, lateFee, graceDays, rules)

	if qrisPath, err := SaveUploadedImage(r, "qris_image", "settings", false, a.Cfg.MaxUploadMB); err == nil && qrisPath != "" {
		_, _ = a.DB.Exec(`UPDATE kos_settings SET qris_image_path = ?`, qrisPath)
	}

	middleware.RecordAudit(a.DB, &u.ID, "update_settings", "kos_settings", 1, "Update pengaturan kos & rekening", middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/finance", "ok", "Pengaturan kos berhasil diperbarui.")
}

func (a *App) AdminCreateStaff(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	name := strings.TrimSpace(r.FormValue("name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	password := strings.TrimSpace(r.FormValue("password"))
	role := r.FormValue("role")
	if role != "owner" && role != "guard" {
		role = "guard"
	}
	if name == "" || phone == "" || password == "" {
		redirectWithFlash(w, r, "/admin/finance", "err", "Nama, nomor HP, dan password wajib diisi.")
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	res, err := a.DB.Exec(`INSERT INTO users (name, phone, password_hash, role, is_active) VALUES (?, ?, ?, ?, 1)`, name, phone, string(hash), role)
	if err != nil {
		redirectWithFlash(w, r, "/admin/finance", "err", "Nomor HP sudah terdaftar.")
		return
	}
	sid, _ := res.LastInsertId()
	middleware.RecordAudit(a.DB, &u.ID, "create_staff", "user", sid, fmt.Sprintf("Tambah akun %s: %s", role, name), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/finance", "ok", "Akun staf "+name+" ditambahkan.")
}

func (a *App) AdminTriggerWAReminders(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	service.RunDailyReminders(a.DB, a.Cfg)
	middleware.RecordAudit(a.DB, &u.ID, "run_wa_reminders", "whatsapp", 0, "Jalankan pengecekan & pengiriman pengingat WA manual", middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/finance", "ok", "Pengecekan pengingat WA telah dijalankan (lihat Log WA).")
}
