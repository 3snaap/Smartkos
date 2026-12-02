package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"smartkos/internal/middleware"
	"smartkos/internal/model"
	"smartkos/internal/service"
)

func (a *App) AdminBilling(w http.ResponseWriter, r *http.Request) {
	statusFilter := r.URL.Query().Get("status")
	query := `
		SELECT i.*, t.full_name AS tenant_name, t.phone AS tenant_phone, r.room_number
		FROM invoices i
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id`
	if statusFilter == "open" {
		query += ` WHERE i.status IN ('unpaid', 'overdue', 'partial', 'waiting_verification')`
	} else if statusFilter == "paid" {
		query += ` WHERE i.status = 'paid'`
	}
	query += ` ORDER BY CASE WHEN i.status IN ('overdue','waiting_verification','unpaid','partial') THEN 0 ELSE 1 END, i.due_date ASC LIMIT 100`

	var invoices []model.Invoice
	_ = a.DB.Select(&invoices, query)
	for i := range invoices {
		invoices[i].RemainingAmount = invoices[i].TotalAmount - invoices[i].PaidAmount
	}

	var pendingPayments []model.Payment
	_ = a.DB.Select(&pendingPayments, `
		SELECT p.*, i.invoice_number, t.full_name AS tenant_name, r.room_number
		FROM payments p
		JOIN invoices i ON i.id = p.invoice_id
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id
		WHERE p.status = 'pending'
		ORDER BY p.created_at DESC`)

	var recentPayments []model.Payment
	_ = a.DB.Select(&recentPayments, `
		SELECT p.*, i.invoice_number, t.full_name AS tenant_name, r.room_number,
		       u.name AS received_by_name, rc.id AS receipt_id, rc.receipt_number
		FROM payments p
		JOIN invoices i ON i.id = p.invoice_id
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id
		LEFT JOIN users u ON u.id = p.received_by_user_id
		LEFT JOIN receipts rc ON rc.payment_id = p.id
		WHERE p.status = 'verified'
		ORDER BY p.paid_at DESC LIMIT 20`)

	var handovers []model.CashHandover
	_ = a.DB.Select(&handovers, `
		SELECT h.*, g.name AS guard_name, o.name AS owner_name
		FROM cash_handovers h
		JOIN users g ON g.id = h.guard_user_id
		LEFT JOIN users o ON o.id = h.owner_user_id
		ORDER BY h.created_at DESC LIMIT 20`)

	now := time.Now()
	summary, _ := service.GetFinanceSummary(a.DB, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()), now)

	a.Ren.Render(w, r, "admin/billing.html", map[string]any{
		"Invoices":        invoices,
		"PendingPayments": pendingPayments,
		"RecentPayments":  recentPayments,
		"Handovers":       handovers,
		"Summary":         summary,
		"Filter":          statusFilter,
		"Today":           now.Format("2006-01-02"),
	})
}

func (a *App) AdminGenerateInvoices(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	created, err := service.GenerateMonthlyInvoices(a.DB)
	if err != nil {
		redirectWithFlash(w, r, "/admin/billing", "err", "Gagal membuat tagihan otomatis: "+err.Error())
		return
	}
	middleware.RecordAudit(a.DB, &u.ID, "generate_invoices", "invoice", 0, fmt.Sprintf("Generate %d tagihan bulanan", created), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/billing", "ok", fmt.Sprintf("%d tagihan periode berjalan berhasil dibuat.", created))
}

func (a *App) AdminAddInvoiceItem(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	invID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	itemType := r.FormValue("item_type")
	if itemType != "extra_fee" && itemType != "late_fee" {
		itemType = "extra_fee"
	}
	desc := strings.TrimSpace(r.FormValue("description"))
	amount, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("amount")), 10, 64)

	if desc == "" || amount <= 0 {
		redirectWithFlash(w, r, "/admin/billing", "err", "Keterangan dan nominal biaya tambahan wajib diisi.")
		return
	}

	_, err := a.DB.Exec(`INSERT INTO invoice_items (invoice_id, item_type, description, amount) VALUES (?, ?, ?, ?)`, invID, itemType, desc, amount)
	if err == nil {
		if itemType == "late_fee" {
			_, _ = a.DB.Exec(`UPDATE invoices SET late_fee = late_fee + ?, total_amount = total_amount + ? WHERE id = ?`, amount, amount, invID)
		} else {
			_, _ = a.DB.Exec(`UPDATE invoices SET subtotal = subtotal + ?, total_amount = total_amount + ? WHERE id = ?`, amount, amount, invID)
		}
		middleware.RecordAudit(a.DB, &u.ID, "add_invoice_item", "invoice", invID, fmt.Sprintf("Tambah %s (%s: %d)", itemType, desc, amount), middleware.ClientIP(r))
	}

	redirectWithFlash(w, r, "/admin/billing", "ok", "Biaya tambahan berhasil dimasukkan ke tagihan.")
}

func (a *App) AdminRecordCashPayment(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	invID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	amount, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("amount")), 10, 64)
	channel := r.FormValue("channel")
	if channel != "cash_guard" && channel != "manual_transfer" {
		channel = "cash_guard"
	}
	notes := strings.TrimSpace(r.FormValue("notes"))

	if amount <= 0 {
		redirectWithFlash(w, r, "/admin/billing", "err", "Nominal pembayaran harus lebih dari 0.")
		return
	}

	snap, err := service.RecordDirectStaffPayment(a.DB, invID, amount, channel, u.ID, u.Name, notes)
	if err != nil {
		redirectWithFlash(w, r, "/admin/billing", "err", "Gagal mencatat pembayaran: "+err.Error())
		return
	}

	middleware.RecordAudit(a.DB, &u.ID, "record_payment", "invoice", invID, fmt.Sprintf("Catat bayar %s sebesar %d (%s)", channel, amount, snap.ReceiptNumber), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/billing", "ok", fmt.Sprintf("Pembayaran tercatat! Kuitansi %s diterbitkan.", snap.ReceiptNumber))
}

func (a *App) AdminVerifyPayment(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	paymentID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)

	snap, err := service.VerifyPaymentAndIssueReceipt(a.DB, paymentID, u.ID, u.Name)
	if err != nil {
		redirectWithFlash(w, r, "/admin/billing", "err", "Verifikasi gagal: "+err.Error())
		return
	}

	// Send automated WA receipt if gateway token is configured.
	waMsg := service.BuildReceiptWAMessage(*snap)
	notifier := service.NewWhatsAppNotifier(a.Cfg)
	if resp, sendErr := notifier.Send(snap.TenantPhone, waMsg); sendErr == nil {
		_, _ = a.DB.Exec(`INSERT INTO whatsapp_logs (phone, message_type, payload, status, provider_response, sent_at) VALUES (?, 'receipt', ?, 'sent', ?, NOW())`,
			snap.TenantPhone, waMsg, resp)
	}

	middleware.RecordAudit(a.DB, &u.ID, "verify_payment", "payment", paymentID, fmt.Sprintf("Verifikasi bukti bayar #%d -> %s", paymentID, snap.ReceiptNumber), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/billing", "ok", "Bukti transfer diverifikasi & kuitansi "+snap.ReceiptNumber+" terbit.")
}

func (a *App) AdminRejectPayment(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	paymentID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	notes := strings.TrimSpace(r.FormValue("notes"))

	var p model.Payment
	if err := a.DB.Get(&p, `SELECT * FROM payments WHERE id = ?`, paymentID); err == nil && p.Status == "pending" {
		_, _ = a.DB.Exec(`UPDATE payments SET status = 'rejected', notes = CONCAT(notes, ' [Ditolak: ', ?, ']') WHERE id = ?`, notes, paymentID)
		_, _ = a.DB.Exec(`UPDATE invoices SET status = 'unpaid' WHERE id = ? AND status = 'waiting_verification'`, p.InvoiceID)
		middleware.RecordAudit(a.DB, &u.ID, "reject_payment", "payment", paymentID, "Tolak bukti transfer: "+notes, middleware.ClientIP(r))
	}
	redirectWithFlash(w, r, "/admin/billing", "ok", "Bukti pembayaran ditolak dan dikembalikan ke status belum bayar.")
}

func (a *App) AdminCreateHandover(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	amount, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("amount")), 10, 64)
	dateStr := strings.TrimSpace(r.FormValue("handover_date"))
	notes := strings.TrimSpace(r.FormValue("notes"))

	if amount <= 0 || dateStr == "" {
		redirectWithFlash(w, r, "/admin/billing", "err", "Nominal dan tanggal setoran wajib diisi.")
		return
	}

	status := "pending"
	var ownerID any = nil
	var confirmedAt any = nil
	if u.Role == "owner" {
		status = "confirmed"
		ownerID = u.ID
		confirmedAt = time.Now()
	}

	res, err := a.DB.Exec(`
		INSERT INTO cash_handovers (guard_user_id, owner_user_id, amount, handover_date, notes, status, confirmed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		u.ID, ownerID, amount, dateStr, notes, status, confirmedAt)
	if err != nil {
		redirectWithFlash(w, r, "/admin/billing", "err", "Gagal mencatat setoran cash.")
		return
	}
	hid, _ := res.LastInsertId()
	middleware.RecordAudit(a.DB, &u.ID, "create_handover", "cash_handover", hid, fmt.Sprintf("Catat setoran cash %d (%s)", amount, status), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/billing", "ok", "Setoran cash dicatat.")
}

func (a *App) AdminConfirmHandover(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	hid, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)

	_, _ = a.DB.Exec(`UPDATE cash_handovers SET status = 'confirmed', owner_user_id = ?, confirmed_at = NOW() WHERE id = ? AND status = 'pending'`, u.ID, hid)
	middleware.RecordAudit(a.DB, &u.ID, "confirm_handover", "cash_handover", hid, fmt.Sprintf("Pemilik konfirmasi terima setoran cash #%d", hid), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/billing", "ok", "Setoran cash telah dikonfirmasi diterima pemilik.")
}

func (a *App) PaymentGatewayWebhook(w http.ResponseWriter, r *http.Request) {
	// Placeholder webhook endpoint ready for Midtrans/Tripay/Xendit signature verification.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ready","provider":"` + a.Cfg.PaymentProvider + `"}`))
}
