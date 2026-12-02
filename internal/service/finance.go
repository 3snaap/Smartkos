package service

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

type FinanceSummary struct {
	PeriodLabel             string
	StartDate               time.Time
	EndDate                 time.Time
	TransferIncome          int64
	GatewayIncome           int64
	CashGuardCollected      int64
	CashHandedOverConfirmed int64
	CashRemainingWithGuard  int64
	TotalVerifiedIncome     int64
	DepositCollected        int64
	DepositHeldTotal        int64
	TotalExpenses           int64
	NetOperatingProfit      int64
	UnpaidInvoicesTotal     int64
	UnpaidInvoicesCount     int
}

func GetFinanceSummary(db *sqlx.DB, startDate, endDate time.Time) (*FinanceSummary, error) {
	startStr := startDate.Format("2006-01-02 00:00:00")
	endStr := endDate.Format("2006-01-02 23:59:59")
	startDay := startDate.Format("2006-01-02")
	endDay := endDate.Format("2006-01-02")

	s := &FinanceSummary{
		PeriodLabel: fmt.Sprintf("%s - %s", startDate.Format("02 Jan 2006"), endDate.Format("02 Jan 2006")),
		StartDate:   startDate,
		EndDate:     endDate,
	}

	_ = db.Get(&s.TransferIncome, `
		SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE status = 'verified' AND channel = 'manual_transfer' AND paid_at BETWEEN ? AND ?`, startStr, endStr)

	_ = db.Get(&s.GatewayIncome, `
		SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE status = 'verified' AND channel = 'payment_gateway' AND paid_at BETWEEN ? AND ?`, startStr, endStr)

	_ = db.Get(&s.CashGuardCollected, `
		SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE status = 'verified' AND channel = 'cash_guard' AND paid_at BETWEEN ? AND ?`, startStr, endStr)

	// Overall guard cash reconciliation across all time so deposit/handover balance never drifts.
	var totalCashAllTime int64
	_ = db.Get(&totalCashAllTime, `
		SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE status = 'verified' AND channel = 'cash_guard'`)
	var totalConfirmedHandoverAllTime int64
	_ = db.Get(&totalConfirmedHandoverAllTime, `
		SELECT COALESCE(SUM(amount), 0) FROM cash_handovers WHERE status = 'confirmed'`)
	s.CashHandedOverConfirmed = totalConfirmedHandoverAllTime
	s.CashRemainingWithGuard = totalCashAllTime - totalConfirmedHandoverAllTime

	s.TotalVerifiedIncome = s.TransferIncome + s.GatewayIncome + s.CashGuardCollected

	// Deposit held by active tenants (liability, separated from operating net profit).
	_ = db.Get(&s.DepositHeldTotal, `
		SELECT COALESCE(SUM(deposit_held), 0) FROM tenants WHERE is_active = 1 AND deposit_status = 'held'`)

	_ = db.Get(&s.TotalExpenses, `
		SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE expense_date BETWEEN ? AND ?`, startDay, endDay)

	s.NetOperatingProfit = s.TotalVerifiedIncome - s.TotalExpenses

	_ = db.Get(&s.UnpaidInvoicesTotal, `
		SELECT COALESCE(SUM(total_amount - paid_amount), 0) FROM invoices
		WHERE status IN ('unpaid', 'waiting_verification', 'partial', 'overdue')`)
	_ = db.Get(&s.UnpaidInvoicesCount, `
		SELECT COUNT(*) FROM invoices
		WHERE status IN ('unpaid', 'waiting_verification', 'partial', 'overdue')`)

	return s, nil
}

func ExportFinanceCSV(db *sqlx.DB, startDate, endDate time.Time) ([]byte, error) {
	summary, err := GetFinanceSummary(db, startDate, endDate)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	_ = w.Write([]string{"LAPORAN KEUANGAN KOS", summary.PeriodLabel})
	_ = w.Write([]string{"Pemasukan Transfer/QRIS", fmt.Sprintf("%d", summary.TransferIncome)})
	_ = w.Write([]string{"Pemasukan Gateway Otomatis", fmt.Sprintf("%d", summary.GatewayIncome)})
	_ = w.Write([]string{"Pemasukan Tunai (Penjaga)", fmt.Sprintf("%d", summary.CashGuardCollected)})
	_ = w.Write([]string{"Total Pemasukan Terverifikasi", fmt.Sprintf("%d", summary.TotalVerifiedIncome)})
	_ = w.Write([]string{"Total Pengeluaran Operasional/Perbaikan", fmt.Sprintf("%d", summary.TotalExpenses)})
	_ = w.Write([]string{"Laba Bersih Operasional", fmt.Sprintf("%d", summary.NetOperatingProfit)})
	_ = w.Write([]string{"Sisa Cash Belum Disetor Penjaga (Kumulatif)", fmt.Sprintf("%d", summary.CashRemainingWithGuard)})
	_ = w.Write([]string{"Total Deposit Aktif Ditahan", fmt.Sprintf("%d", summary.DepositHeldTotal)})
	_ = w.Write([]string{})

	_ = w.Write([]string{"--- RINCIAN PEMASUKAN ---"})
	_ = w.Write([]string{"Tanggal", "No Tagihan", "Kamar", "Penghuni", "Metode", "Nominal", "Catatan"})

	var payRows []struct {
		PaidAt        time.Time `db:"paid_at"`
		InvoiceNumber string    `db:"invoice_number"`
		RoomNumber    string    `db:"room_number"`
		TenantName    string    `db:"tenant_name"`
		Channel       string    `db:"channel"`
		Amount        int64     `db:"amount"`
		Notes         string    `db:"notes"`
	}
	_ = db.Select(&payRows, `
		SELECT p.paid_at, i.invoice_number, r.room_number, t.full_name AS tenant_name, p.channel, p.amount, p.notes
		FROM payments p
		JOIN invoices i ON i.id = p.invoice_id
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id
		WHERE p.status = 'verified' AND p.paid_at BETWEEN ? AND ?
		ORDER BY p.paid_at ASC`,
		startDate.Format("2006-01-02 00:00:00"), endDate.Format("2006-01-02 23:59:59"))

	for _, r := range payRows {
		_ = w.Write([]string{
			r.PaidAt.Format("2006-01-02 15:04"),
			r.InvoiceNumber, r.RoomNumber, r.TenantName, r.Channel,
			fmt.Sprintf("%d", r.Amount), r.Notes,
		})
	}

	_ = w.Write([]string{})
	_ = w.Write([]string{"--- RINCIAN PENGELUARAN ---"})
	_ = w.Write([]string{"Tanggal", "Kategori", "Kamar", "Keterangan", "Nominal"})

	var expRows []struct {
		ExpenseDate time.Time `db:"expense_date"`
		Category    string    `db:"category"`
		RoomNumber  string    `db:"room_number"`
		Description string    `db:"description"`
		Amount      int64     `db:"amount"`
	}
	_ = db.Select(&expRows, `
		SELECT e.expense_date, e.category, COALESCE(r.room_number, 'Umum') AS room_number, e.description, e.amount
		FROM expenses e
		LEFT JOIN rooms r ON r.id = e.room_id
		WHERE e.expense_date BETWEEN ? AND ?
		ORDER BY e.expense_date ASC`,
		startDate.Format("2006-01-02"), endDate.Format("2006-01-02"))

	for _, e := range expRows {
		_ = w.Write([]string{
			e.ExpenseDate.Format("2006-01-02"),
			e.Category, e.RoomNumber, e.Description,
			fmt.Sprintf("%d", e.Amount),
		})
	}

	w.Flush()
	return buf.Bytes(), w.Error()
}
