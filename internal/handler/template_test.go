package handler

import (
	"testing"

	"smartkos/internal/config"
)

func TestAllTemplatesParse(t *testing.T) {
	cfg := config.Load()
	ren, err := NewRenderer(nil, cfg, "../../web/templates")
	if err != nil {
		t.Fatalf("failed to parse templates: %v", err)
	}

	expected := []string{
		"public/catalog.html",
		"public/room_detail.html",
		"public/login.html",
		"partials_pages/receipt.html",
		"admin/dashboard.html",
		"admin/rooms.html",
		"admin/room_detail.html",
		"admin/checkin.html",
		"admin/tenant_detail.html",
		"admin/billing.html",
		"admin/tickets.html",
		"admin/expenses.html",
		"admin/finance.html",
		"tenant/home.html",
		"tenant/invoices.html",
		"tenant/tickets.html",
		"tenant/guests.html",
	}

	for _, name := range expected {
		if _, ok := ren.templates[name]; !ok {
			t.Errorf("missing parsed template: %s", name)
		}
	}
}
