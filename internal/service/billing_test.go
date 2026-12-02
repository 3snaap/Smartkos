package service

import (
	"testing"
	"time"
)

func TestCurrentBillingWindow(t *testing.T) {
	ref := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	start, end, due := currentBillingWindow(5, ref)
	if start.Format("2006-01-02") != "2026-12-05" {
		t.Fatalf("expected 2026-12-05, got %s", start.Format("2006-01-02"))
	}
	if end.Format("2006-01-02") != "2027-01-04" {
		t.Fatalf("expected 2027-01-04, got %s", end.Format("2006-01-02"))
	}
	if !due.Equal(start) {
		t.Fatalf("expected due == start")
	}

	// Reference day before billingDay should return previous month's cycle.
	startPrev, endPrev, _ := currentBillingWindow(15, ref)
	if startPrev.Format("2006-01-02") != "2026-11-15" || endPrev.Format("2006-01-02") != "2026-12-14" {
		t.Fatalf("unexpected previous window: %s - %s", startPrev.Format("2006-01-02"), endPrev.Format("2006-01-02"))
	}
}

func TestFormatIDRText(t *testing.T) {
	if got := FormatIDRText(1500000); got != "Rp 1.500.000" {
		t.Fatalf("unexpected rupiah format: %s", got)
	}
	if got := FormatIDRText(-50000); got != "-Rp 50.000" {
		t.Fatalf("unexpected negative rupiah format: %s", got)
	}
}
