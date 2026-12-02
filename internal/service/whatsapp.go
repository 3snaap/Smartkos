package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"smartkos/internal/config"
	"smartkos/internal/model"
)

type WhatsAppNotifier interface {
	Send(phone, message string) (string, error)
}

func NewWhatsAppNotifier(cfg *config.Config) WhatsAppNotifier {
	if strings.TrimSpace(cfg.WAAPIToken) == "" || cfg.WAProvider == "mock" {
		return &MockWANotifier{}
	}
	switch strings.ToLower(cfg.WAProvider) {
	case "fonnte":
		return &FonnteNotifier{APIURL: cfg.WAAPIURL, Token: cfg.WAAPIToken}
	case "wablas":
		return &WablasNotifier{APIURL: cfg.WAAPIURL, Token: cfg.WAAPIToken}
	default:
		return &MockWANotifier{}
	}
}

type MockWANotifier struct{}

func (m *MockWANotifier) Send(phone, message string) (string, error) {
	log.Printf("[WA-MOCK] To: %s | Msg: %s", phone, strings.ReplaceAll(message, "\n", " "))
	return "mock-logged", nil
}

type FonnteNotifier struct {
	APIURL string
	Token  string
}

func (f *FonnteNotifier) Send(phone, message string) (string, error) {
	form := url.Values{}
	form.Set("target", normalizeWAPhone(phone))
	form.Set("message", message)

	req, err := http.NewRequest(http.MethodPost, f.APIURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", f.Token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return string(body), fmt.Errorf("fonnte status %d", resp.StatusCode)
	}
	return string(body), nil
}

type WablasNotifier struct {
	APIURL string
	Token  string
}

func (w *WablasNotifier) Send(phone, message string) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"phone":   normalizeWAPhone(phone),
		"message": message,
	})
	req, err := http.NewRequest(http.MethodPost, w.APIURL, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", w.Token)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return string(body), fmt.Errorf("wablas status %d", resp.StatusCode)
	}
	return string(body), nil
}

func normalizeWAPhone(phone string) string {
	p := strings.TrimSpace(phone)
	p = strings.ReplaceAll(p, " ", "")
	p = strings.ReplaceAll(p, "-", "")
	p = strings.ReplaceAll(p, "+", "")
	if strings.HasPrefix(p, "0") {
		return "62" + p[1:]
	}
	return p
}

func FormatIDRText(amount int64) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := fmt.Sprintf("%d", amount)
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

func BuildInvoiceReminderMessage(kosName, tenantName, roomNumber, invoiceNo string, dueDate time.Time, remaining int64, msgType string, bankInfo string) string {
	dueStr := dueDate.Format("02 Jan 2006")
	header := "Pengingat Tagihan Kos"
	switch msgType {
	case "reminder_h3":
		header = "Pengingat H-3 Jatuh Tempo Kos"
	case "reminder_due":
		header = "Jatuh Tempo Pembayaran Kos Hari Ini"
	case "overdue":
		header = "Tagihan Kos Melewati Jatuh Tempo"
	}
	return fmt.Sprintf("*%s - %s*\nHalo %s (Kamar %s),\nNo. Tagihan: %s\nJatuh Tempo: %s\nTotal Tagihan: *%s*\n\n%s\nTerima kasih.",
		header, kosName, tenantName, roomNumber, invoiceNo, dueStr, FormatIDRText(remaining), bankInfo)
}

func BuildReceiptWAMessage(snap model.ReceiptSnapshot) string {
	return fmt.Sprintf("*Kuitansi Lunas - %s*\nNo. Kuitansi: %s\nPenghuni: %s (Kamar %s)\nNo. Tagihan: %s\nNominal: *%s*\nTanggal Bayar: %s\n\nPembayaran telah tercatat resmi. Terima kasih.",
		snap.KosName, snap.ReceiptNumber, snap.TenantName, snap.RoomNumber, snap.InvoiceNumber, FormatIDRText(snap.Amount), snap.PaidAt)
}

func RunDailyReminders(db *sqlx.DB, cfg *config.Config) {
	if !cfg.WAReminderEnabled {
		return
	}
	var setting model.KosSetting
	_ = db.Get(&setting, "SELECT * FROM kos_settings ORDER BY id ASC LIMIT 1")
	bankInfo := ""
	if setting.BankName != "" && setting.BankAccountNumber != "" {
		bankInfo = fmt.Sprintf("Pembayaran via transfer %s %s a.n %s, atau tunai ke penjaga kos.",
			setting.BankName, setting.BankAccountNumber, setting.BankAccountHolder)
	}

	// Mark overdue invoices and apply daily late fee if past grace period.
	today := time.Now().Truncate(24 * time.Hour)
	var openInvoices []model.Invoice
	err := db.Select(&openInvoices, `
		SELECT i.*, t.full_name AS tenant_name, t.phone AS tenant_phone, r.room_number
		FROM invoices i
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id
		WHERE i.status IN ('unpaid', 'partial', 'overdue') AND t.is_active = 1`)
	if err != nil {
		log.Printf("[scheduler] query open invoices error: %v", err)
		return
	}

	notifier := NewWhatsAppNotifier(cfg)
	for _, inv := range openInvoices {
		due := inv.DueDate.Truncate(24 * time.Hour)
		diffDays := int(due.Sub(today).Hours() / 24)

		// Update overdue status & late fee if passed grace days.
		if diffDays < 0 {
			daysLate := -diffDays
			if inv.Status == "unpaid" {
				_, _ = db.Exec(`UPDATE invoices SET status = 'overdue' WHERE id = ?`, inv.ID)
			}
			if setting.LateFeePerDay > 0 && daysLate > setting.LateFeeGraceDays {
				billableLateDays := int64(daysLate - setting.LateFeeGraceDays)
				targetLateFee := billableLateDays * setting.LateFeePerDay
				if targetLateFee > inv.LateFee {
					newTotal := inv.Subtotal + targetLateFee
					_, _ = db.Exec(`UPDATE invoices SET late_fee = ?, total_amount = ? WHERE id = ?`,
						targetLateFee, newTotal, inv.ID)
					inv.LateFee = targetLateFee
					inv.TotalAmount = newTotal
				}
			}
		}

		// Determine if reminder should be sent today (H-3, H-0, or every 3 days when overdue).
		var msgType string
		switch {
		case diffDays == 3:
			msgType = "reminder_h3"
		case diffDays == 0:
			msgType = "reminder_due"
		case diffDays < 0 && (-diffDays == 1 || (-diffDays)%3 == 0):
			msgType = "overdue"
		default:
			continue
		}

		if inv.LastReminderSentAt.Valid && inv.LastReminderSentAt.Time.Format("2006-01-02") == today.Format("2006-01-02") {
			continue
		}

		remaining := inv.TotalAmount - inv.PaidAmount
		if remaining <= 0 {
			continue
		}

		msg := BuildInvoiceReminderMessage(setting.KosName, inv.TenantName, inv.RoomNumber, inv.InvoiceNumber, inv.DueDate, remaining, msgType, bankInfo)
		respText, sendErr := notifier.Send(inv.TenantPhone, msg)
		status := "sent"
		if sendErr != nil {
			status = "failed"
			respText = sendErr.Error()
		}
		_, _ = db.Exec(`
			INSERT INTO whatsapp_logs (tenant_id, invoice_id, phone, message_type, payload, status, provider_response, sent_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, NOW())`,
			inv.TenantID, inv.ID, inv.TenantPhone, msgType, msg, status, respText)
		if status == "sent" {
			_, _ = db.Exec(`UPDATE invoices SET last_reminder_sent_at = NOW() WHERE id = ?`, inv.ID)
		}
	}
}
