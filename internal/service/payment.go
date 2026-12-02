package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"smartkos/internal/model"
)

type PaymentGateway interface {
	ProviderName() string
	CreateSnapOrLink(inv model.Invoice) (string, error)
}

type ManualGateway struct{}

func (m *ManualGateway) ProviderName() string { return "manual" }
func (m *ManualGateway) CreateSnapOrLink(_ model.Invoice) (string, error) {
	return "", fmt.Errorf("payment gateway otomatis belum diaktifkan; gunakan transfer manual/QRIS atau tunai")
}

func NewPaymentGateway(provider string) PaymentGateway {
	// Ready to extend with Midtrans / Tripay / Xendit implementations.
	return &ManualGateway{}
}

// GenerateMonthlyInvoices creates missing monthly rent invoices for active tenants
// aligned to each tenant's personal billing_day (tanggal masuk).
func GenerateMonthlyInvoices(db *sqlx.DB) (int, error) {
	var tenants []struct {
		model.Tenant
		RoomPrice int64 `db:"room_price"`
	}
	err := db.Select(&tenants, `
		SELECT t.*, r.room_number, r.price_monthly AS room_price
		FROM tenants t
		JOIN rooms r ON r.id = t.room_id
		WHERE t.is_active = 1`)
	if err != nil {
		return 0, err
	}

	now := time.Now()
	created := 0
	for _, t := range tenants {
		periodStart, periodEnd, dueDate := currentBillingWindow(t.BillingDay, now)

		// Skip if tenant checked in after current period end, or invoice for this period already exists.
		if t.CheckinDate.After(periodEnd) {
			continue
		}
		var exists int
		err := db.Get(&exists, `
			SELECT COUNT(*) FROM invoices
			WHERE tenant_id = ? AND period_start = ?`,
			t.ID, periodStart.Format("2006-01-02"))
		if err != nil || exists > 0 {
			continue
		}

		if err := createRentInvoice(db, t.Tenant, t.RoomPrice, periodStart, periodEnd, dueDate, 0); err == nil {
			created++
		}
	}
	return created, nil
}

func CreateInitialCheckinInvoice(db *sqlx.DB, tenant model.Tenant, monthlyRent int64, depositAmount int64) error {
	periodStart := tenant.CheckinDate
	periodEnd := periodStart.AddDate(0, 1, -1)
	dueDate := tenant.CheckinDate
	return createRentInvoice(db, tenant, monthlyRent, periodStart, periodEnd, dueDate, depositAmount)
}

func createRentInvoice(db *sqlx.DB, tenant model.Tenant, monthlyRent int64, periodStart, periodEnd, dueDate time.Time, depositAmount int64) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	subtotal := monthlyRent + depositAmount
	invNo := fmt.Sprintf("INV-%s-R%s-%02d", periodStart.Format("200601"), tenant.RoomNumber, tenant.ID%100)
	// Ensure uniqueness if regenerated on same month.
	var dup int
	_ = tx.Get(&dup, `SELECT COUNT(*) FROM invoices WHERE invoice_number = ?`, invNo)
	if dup > 0 {
		invNo = fmt.Sprintf("%s-%d", invNo, time.Now().Unix()%1000)
	}

	res, err := tx.Exec(`
		INSERT INTO invoices (invoice_number, tenant_id, room_id, period_start, period_end, due_date, subtotal, late_fee, total_amount, paid_amount, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, 0, 'unpaid')`,
		invNo, tenant.ID, tenant.RoomID,
		periodStart.Format("2006-01-02"), periodEnd.Format("2006-01-02"), dueDate.Format("2006-01-02"),
		subtotal, subtotal,
	)
	if err != nil {
		return err
	}
	invID, _ := res.LastInsertId()

	_, err = tx.Exec(`
		INSERT INTO invoice_items (invoice_id, item_type, description, amount)
		VALUES (?, 'rent', ?, ?)`,
		invID, fmt.Sprintf("Sewa Kamar %s (%s - %s)", tenant.RoomNumber, periodStart.Format("02 Jan"), periodEnd.Format("02 Jan 2006")), monthlyRent)
	if err != nil {
		return err
	}

	if depositAmount > 0 {
		_, err = tx.Exec(`
			INSERT INTO invoice_items (invoice_id, item_type, description, amount)
			VALUES (?, 'deposit', 'Uang Jaminan / Deposit Awal', ?)`,
			invID, depositAmount)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func currentBillingWindow(billingDay int, ref time.Time) (time.Time, time.Time, time.Time) {
	if billingDay < 1 {
		billingDay = 1
	}
	if billingDay > 28 {
		billingDay = 28
	}
	year, month, day := ref.Date()
	var start time.Time
	if day >= billingDay {
		start = time.Date(year, month, billingDay, 0, 0, 0, 0, ref.Location())
	} else {
		prev := ref.AddDate(0, -1, 0)
		start = time.Date(prev.Year(), prev.Month(), billingDay, 0, 0, 0, 0, ref.Location())
	}
	end := start.AddDate(0, 1, -1)
	return start, end, start
}

// VerifyAndIssueReceipt verifies an existing pending payment (or creates & verifies a cash/staff payment)
// and generates a permanent immutable digital receipt.
func VerifyPaymentAndIssueReceipt(db *sqlx.DB, paymentID int64, verifierUserID int64, verifierName string) (*model.ReceiptSnapshot, error) {
	tx, err := db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var p model.Payment
	if err := tx.Get(&p, `SELECT * FROM payments WHERE id = ? FOR UPDATE`, paymentID); err != nil {
		return nil, err
	}
	if p.Status == "verified" {
		return nil, fmt.Errorf("pembayaran sudah terverifikasi sebelumnya")
	}

	if _, err := tx.Exec(`UPDATE payments SET status = 'verified', received_by_user_id = ? WHERE id = ?`, verifierUserID, paymentID); err != nil {
		return nil, err
	}

	snap, err := applyPaymentAndCreateReceiptTx(tx, p.InvoiceID, p.ID, p.Amount, p.Channel, verifierName, p.PaidAt, p.Notes)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return snap, nil
}

func RecordDirectStaffPayment(db *sqlx.DB, invoiceID int64, amount int64, channel string, staffUserID int64, staffName string, notes string) (*model.ReceiptSnapshot, error) {
	tx, err := db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	now := time.Now()
	res, err := tx.Exec(`
		INSERT INTO payments (invoice_id, amount, channel, status, received_by_user_id, paid_at, notes)
		VALUES (?, ?, ?, 'verified', ?, ?, ?)`,
		invoiceID, amount, channel, staffUserID, now, notes)
	if err != nil {
		return nil, err
	}
	paymentID, _ := res.LastInsertId()

	snap, err := applyPaymentAndCreateReceiptTx(tx, invoiceID, paymentID, amount, channel, staffName, now, notes)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return snap, nil
}

func applyPaymentAndCreateReceiptTx(tx *sqlx.Tx, invoiceID, paymentID, amount int64, channel, receiverName string, paidAt time.Time, notes string) (*model.ReceiptSnapshot, error) {
	var inv model.Invoice
	err := tx.Get(&inv, `
		SELECT i.*, t.full_name AS tenant_name, t.phone AS tenant_phone, r.room_number
		FROM invoices i
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id
		WHERE i.id = ? FOR UPDATE`, invoiceID)
	if err != nil {
		return nil, err
	}

	newPaid := inv.PaidAmount + amount
	newStatus := "partial"
	if newPaid >= inv.TotalAmount {
		newStatus = "paid"
	}

	if _, err := tx.Exec(`UPDATE invoices SET paid_amount = ?, status = ? WHERE id = ?`, newPaid, newStatus, invoiceID); err != nil {
		return nil, err
	}

	// If invoice contains a deposit item and is now fully paid, mark tenant deposit_status as held.
	if newStatus == "paid" {
		var depSum sql.NullInt64
		_ = tx.Get(&depSum, `SELECT COALESCE(SUM(amount), 0) FROM invoice_items WHERE invoice_id = ? AND item_type = 'deposit'`, invoiceID)
		if depSum.Valid && depSum.Int64 > 0 {
			_, _ = tx.Exec(`UPDATE tenants SET deposit_held = deposit_held + ?, deposit_status = 'held' WHERE id = ?`, depSum.Int64, inv.TenantID)
		}
	}

	var setting model.KosSetting
	_ = tx.Get(&setting, `SELECT * FROM kos_settings ORDER BY id ASC LIMIT 1`)

	receiptNo := fmt.Sprintf("KWT-%s-%05d", paidAt.Format("200601"), paymentID)
	snap := model.ReceiptSnapshot{
		ReceiptNumber: receiptNo,
		InvoiceNumber: inv.InvoiceNumber,
		KosName:       setting.KosName,
		KosAddress:    setting.Address,
		TenantName:    inv.TenantName,
		TenantPhone:   inv.TenantPhone,
		RoomNumber:    inv.RoomNumber,
		PeriodText:    fmt.Sprintf("%s s/d %s", inv.PeriodStart.Format("02 Jan 2006"), inv.PeriodEnd.Format("02 Jan 2006")),
		Amount:        amount,
		Channel:       channel,
		ReceivedBy:    receiverName,
		PaidAt:        paidAt.Format("02 Jan 2006 15:04"),
		Notes:         notes,
	}
	snapBytes, _ := json.Marshal(snap)

	_, err = tx.Exec(`
		INSERT INTO receipts (receipt_number, payment_id, issued_at, snapshot_json)
		VALUES (?, ?, ?, ?)`,
		receiptNo, paymentID, paidAt, string(snapBytes))
	if err != nil {
		return nil, err
	}

	return &snap, nil
}
