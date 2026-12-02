package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"smartkos/internal/middleware"
	"smartkos/internal/model"
)

func (a *App) currentActiveTenant(r *http.Request) (*model.Tenant, error) {
	u := middleware.CurrentUser(r)
	if u == nil {
		return nil, fmt.Errorf("unauthorized")
	}
	var t model.Tenant
	err := a.DB.Get(&t, `
		SELECT t.*, r.room_number
		FROM tenants t
		JOIN rooms r ON r.id = t.room_id
		WHERE t.user_id = ? AND t.is_active = 1
		ORDER BY t.id DESC LIMIT 1`, u.ID)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (a *App) TenantHome(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/", "err", "Profil penghuni aktif tidak ditemukan.")
		return
	}

	var openInvoices []model.Invoice
	_ = a.DB.Select(&openInvoices, `
		SELECT i.*, r.room_number
		FROM invoices i
		JOIN rooms r ON r.id = i.room_id
		WHERE i.tenant_id = ? AND i.status != 'paid'
		ORDER BY i.due_date ASC`, tenant.ID)
	for i := range openInvoices {
		openInvoices[i].RemainingAmount = openInvoices[i].TotalAmount - openInvoices[i].PaidAmount
	}

	var announcements []model.Announcement
	_ = a.DB.Select(&announcements, `
		SELECT a.*, u.name AS created_by_name
		FROM announcements a
		JOIN users u ON u.id = a.created_by_user_id
		ORDER BY a.is_pinned DESC, a.published_at DESC LIMIT 8`)

	var recentTickets []model.MaintenanceTicket
	_ = a.DB.Select(&recentTickets, `
		SELECT m.*, r.room_number
		FROM maintenance_tickets m
		JOIN rooms r ON r.id = m.room_id
		WHERE m.tenant_id = ?
		ORDER BY m.created_at DESC LIMIT 5`, tenant.ID)

	a.Ren.Render(w, r, "tenant/home.html", map[string]any{
		"Tenant":        tenant,
		"OpenInvoices":  openInvoices,
		"Announcements": announcements,
		"RecentTickets": recentTickets,
	})
}

func (a *App) TenantInvoices(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/", "err", "Profil penghuni aktif tidak ditemukan.")
		return
	}

	var invoices []model.Invoice
	_ = a.DB.Select(&invoices, `
		SELECT i.*, r.room_number
		FROM invoices i
		JOIN rooms r ON r.id = i.room_id
		WHERE i.tenant_id = ?
		ORDER BY i.due_date DESC`, tenant.ID)
	for i := range invoices {
		invoices[i].RemainingAmount = invoices[i].TotalAmount - invoices[i].PaidAmount
	}

	var payments []model.Payment
	_ = a.DB.Select(&payments, `
		SELECT p.*, i.invoice_number, r.room_number, rc.id AS receipt_id, rc.receipt_number
		FROM payments p
		JOIN invoices i ON i.id = p.invoice_id
		JOIN rooms r ON r.id = i.room_id
		LEFT JOIN receipts rc ON rc.payment_id = p.id
		WHERE i.tenant_id = ?
		ORDER BY p.paid_at DESC`, tenant.ID)

	a.Ren.Render(w, r, "tenant/invoices.html", map[string]any{
		"Tenant":   tenant,
		"Invoices": invoices,
		"Payments": payments,
	})
}

func (a *App) TenantUploadProof(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/login", "err", "Silakan login kembali.")
		return
	}
	if err := r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20); err != nil {
		redirectWithFlash(w, r, "/tenant/invoices", "err", "Gagal membaca file bukti bayar.")
		return
	}

	invoiceID, _ := strconv.ParseInt(r.FormValue("invoice_id"), 10, 64)
	amount, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("amount")), 10, 64)
	notes := strings.TrimSpace(r.FormValue("notes"))

	var inv model.Invoice
	if err := a.DB.Get(&inv, `SELECT * FROM invoices WHERE id = ? AND tenant_id = ?`, invoiceID, tenant.ID); err != nil {
		redirectWithFlash(w, r, "/tenant/invoices", "err", "Tagihan tidak ditemukan.")
		return
	}
	if amount <= 0 {
		amount = inv.TotalAmount - inv.PaidAmount
	}

	proofPath, err := SaveUploadedImage(r, "proof_photo", "proofs", true, a.Cfg.MaxUploadMB)
	if err != nil || proofPath == "" {
		msg := "Foto bukti transfer wajib diunggah."
		if err != nil {
			msg = err.Error()
		}
		redirectWithFlash(w, r, "/tenant/invoices", "err", msg)
		return
	}

	_, err = a.DB.Exec(`
		INSERT INTO payments (invoice_id, amount, channel, proof_photo_path, status, paid_at, notes)
		VALUES (?, ?, 'manual_transfer', ?, 'pending', NOW(), ?)`,
		invoiceID, amount, proofPath, notes)
	if err != nil {
		redirectWithFlash(w, r, "/tenant/invoices", "err", "Gagal mengirim bukti pembayaran.")
		return
	}

	_, _ = a.DB.Exec(`UPDATE invoices SET status = 'waiting_verification' WHERE id = ?`, invoiceID)
	redirectWithFlash(w, r, "/tenant/invoices", "ok", "Bukti transfer dikirim! Menunggu konfirmasi penjaga/pemilik kos.")
}

func (a *App) TenantTickets(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/", "err", "Profil penghuni tidak ditemukan.")
		return
	}

	var tickets []model.MaintenanceTicket
	_ = a.DB.Select(&tickets, `
		SELECT m.*, r.room_number
		FROM maintenance_tickets m
		JOIN rooms r ON r.id = m.room_id
		WHERE m.room_id = ?
		ORDER BY m.created_at DESC`, tenant.RoomID)

	a.Ren.Render(w, r, "tenant/tickets.html", map[string]any{
		"Tenant":  tenant,
		"Tickets": tickets,
	})
}

func (a *App) TenantCreateTicket(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/login", "err", "Silakan login kembali.")
		return
	}
	if err := r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20); err != nil {
		redirectWithFlash(w, r, "/tenant/tickets", "err", "Gagal membaca foto kerusakan.")
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	desc := strings.TrimSpace(r.FormValue("description"))
	if title == "" {
		redirectWithFlash(w, r, "/tenant/tickets", "err", "Judul keluhan wajib diisi.")
		return
	}

	photoPath, err := SaveUploadedImage(r, "photo", "tickets", false, a.Cfg.MaxUploadMB)
	if err != nil || photoPath == "" {
		msg := "Foto kerusakan wajib dilampirkan."
		if err != nil {
			msg = err.Error()
		}
		redirectWithFlash(w, r, "/tenant/tickets", "err", msg)
		return
	}

	_, err = a.DB.Exec(`
		INSERT INTO maintenance_tickets (room_id, tenant_id, title, description, photo_path, status)
		VALUES (?, ?, ?, ?, ?, 'masuk')`,
		tenant.RoomID, tenant.ID, title, desc, photoPath)
	if err != nil {
		redirectWithFlash(w, r, "/tenant/tickets", "err", "Gagal menyimpan aduan.")
		return
	}

	redirectWithFlash(w, r, "/tenant/tickets", "ok", "Aduan kerusakan berhasil dikirim dan tercatat di riwayat kamar.")
}

func (a *App) TenantGuests(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/", "err", "Profil penghuni tidak ditemukan.")
		return
	}

	var guests []model.GuestLog
	_ = a.DB.Select(&guests, `
		SELECT g.*, r.room_number
		FROM guest_logs g
		JOIN rooms r ON r.id = g.room_id
		WHERE g.tenant_id = ?
		ORDER BY g.created_at DESC LIMIT 20`, tenant.ID)

	a.Ren.Render(w, r, "tenant/guests.html", map[string]any{
		"Tenant": tenant,
		"Guests": guests,
		"Now":    time.Now().Format("2006-01-02T15:04"),
	})
}

func (a *App) TenantReportGuest(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/login", "err", "Silakan login kembali.")
		return
	}
	guestName := strings.TrimSpace(r.FormValue("guest_name"))
	guestIDNote := strings.TrimSpace(r.FormValue("guest_id_note"))
	checkinStr := strings.TrimSpace(r.FormValue("checkin_at"))
	notes := strings.TrimSpace(r.FormValue("notes"))

	if guestName == "" || checkinStr == "" {
		redirectWithFlash(w, r, "/tenant/guests", "err", "Nama tamu dan waktu datang wajib diisi.")
		return
	}
	checkinAt, err := time.Parse("2006-01-02T15:04", checkinStr)
	if err != nil {
		checkinAt = time.Now()
	}

	_, err = a.DB.Exec(`
		INSERT INTO guest_logs (tenant_id, room_id, guest_name, guest_id_note, checkin_at, notes, status)
		VALUES (?, ?, ?, ?, ?, ?, 'reported')`,
		tenant.ID, tenant.RoomID, guestName, guestIDNote, checkinAt, notes)
	if err != nil {
		redirectWithFlash(w, r, "/tenant/guests", "err", "Gagal melaporkan tamu.")
		return
	}

	redirectWithFlash(w, r, "/tenant/guests", "ok", "Laporan tamu menginap berhasil dicatat untuk keamanan kos & RT/RW.")
}

func (a *App) TenantAgreeRules(w http.ResponseWriter, r *http.Request) {
	tenant, err := a.currentActiveTenant(r)
	if err != nil {
		redirectWithFlash(w, r, "/login", "err", "Silakan login kembali.")
		return
	}
	_, _ = a.DB.Exec(`UPDATE tenants SET rules_agreed_at = NOW() WHERE id = ?`, tenant.ID)
	redirectWithFlash(w, r, "/tenant", "ok", "Persetujuan tata tertib kos tercatat.")
}
