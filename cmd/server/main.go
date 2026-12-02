package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"smartkos/internal/config"
	"smartkos/internal/database"
	"smartkos/internal/handler"
	"smartkos/internal/middleware"
	"smartkos/internal/service"
)

func main() {
	cfg := config.Load()

	// Ensure upload directories exist.
	for _, dir := range []string{
		filepath.Join("uploads", "public", "rooms"),
		filepath.Join("uploads", "public", "tickets"),
		filepath.Join("uploads", "public", "expenses"),
		filepath.Join("uploads", "public", "settings"),
		filepath.Join("uploads", "private", "ktp"),
		filepath.Join("uploads", "private", "proofs"),
	} {
		_ = os.MkdirAll(dir, 0o755)
	}

	db, err := database.ConnectAndMigrate(cfg, filepath.Join("migrations", "001_init.sql"))
	if err != nil {
		log.Fatalf("Gagal koneksi/migrasi MySQL: %v", err)
	}
	defer db.Close()

	ren, err := handler.NewRenderer(db, cfg, filepath.Join("web", "templates"))
	if err != nil {
		log.Fatalf("Gagal memuat template HTML: %v", err)
	}

	app := &handler.App{
		DB:  db,
		Cfg: cfg,
		Ren: ren,
	}

	// Background scheduler for monthly invoice generation & daily WA due-date reminders.
	go startDailyScheduler(app)

	r := chi.NewRouter()
	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(middleware.LoadUser(db))

	// Static & public uploads
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.Dir(filepath.Join("web", "static")))))
	r.Handle("/uploads/*", http.StripPrefix("/uploads/", http.FileServer(http.Dir(filepath.Join("uploads", "public")))))

	// Protected private uploads (KTP, payment proofs)
	r.Get("/files/private/{subDir}/{filename}", app.ServePrivateFile)

	// Public catalog & auth
	r.Get("/", app.PublicCatalog)
	r.Get("/rooms/{id}", app.PublicRoomDetail)
	r.Post("/bookings", app.SubmitBooking)
	r.Get("/login", app.LoginPage)
	r.Post("/login", app.LoginPost)
	r.Post("/logout", app.LogoutPost)

	// Webhook slot for Payment Gateway
	r.Post("/webhooks/payment", app.PaymentGatewayWebhook)

	// Shared authenticated routes (receipt viewer)
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireAuth)
		r.Get("/receipts/{id}", app.ViewReceipt)
	})

	// Tenant portal
	r.Route("/tenant", func(r chi.Router) {
		r.Use(middleware.RequireRoles("tenant"))
		r.Get("/", app.TenantHome)
		r.Get("/invoices", app.TenantInvoices)
		r.Post("/invoices/upload-proof", app.TenantUploadProof)
		r.Get("/tickets", app.TenantTickets)
		r.Post("/tickets", app.TenantCreateTicket)
		r.Get("/guests", app.TenantGuests)
		r.Post("/guests", app.TenantReportGuest)
		r.Post("/agree-rules", app.TenantAgreeRules)
	})

	// Admin & Guard dashboard
	r.Route("/admin", func(r chi.Router) {
		r.Use(middleware.RequireRoles("owner", "guard"))
		r.Get("/", app.AdminDashboard)
		r.Get("/rooms", app.AdminRooms)
		r.Post("/rooms", app.AdminCreateRoom)
		r.Get("/rooms/{id}", app.AdminRoomDetail)
		r.Post("/rooms/{id}", app.AdminUpdateRoom)
		r.Post("/bookings/{id}/action", app.AdminBookingAction)
		r.Get("/checkin", app.AdminCheckinPage)
		r.Post("/checkin", app.AdminCheckinPost)
		r.Get("/tenants/{id}", app.AdminTenantDetail)
		r.Post("/tenants/{id}", app.AdminUpdateTenant)
		r.Post("/tenants/{id}/checkout", app.AdminCheckoutTenant)
		r.Post("/guests/{id}/action", app.AdminGuestAction)

		r.Get("/billing", app.AdminBilling)
		r.Post("/billing/generate", app.AdminGenerateInvoices)
		r.Post("/billing/{id}/items", app.AdminAddInvoiceItem)
		r.Post("/billing/{id}/pay", app.AdminRecordCashPayment)
		r.Post("/payments/{id}/verify", app.AdminVerifyPayment)
		r.Post("/payments/{id}/reject", app.AdminRejectPayment)
		r.Post("/handovers", app.AdminCreateHandover)

		r.Get("/tickets", app.AdminTicketsAndAnnouncements)
		r.Post("/tickets/{id}", app.AdminUpdateTicket)
		r.Post("/announcements", app.AdminCreateAnnouncement)
		r.Get("/expenses", app.AdminExpenses)
		r.Post("/expenses", app.AdminCreateExpense)

		// Owner-only financial reports, cash handover confirmation, settings, and audit logs
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireRoles("owner"))
			r.Post("/handovers/{id}/confirm", app.AdminConfirmHandover)
			r.Get("/finance", app.AdminFinanceReport)
			r.Get("/finance/export.csv", app.AdminFinanceExportCSV)
			r.Post("/settings", app.AdminUpdateSettings)
			r.Post("/staff", app.AdminCreateStaff)
			r.Post("/wa/run-reminders", app.AdminTriggerWAReminders)
		})
	})

	addr := ":" + cfg.AppPort
	log.Printf("Smart Kos PWA berjalan di http://localhost%s", addr)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatal(err)
	}
}

func startDailyScheduler(app *handler.App) {
	runOnce := func() {
		if n, err := service.GenerateMonthlyInvoices(app.DB); err == nil && n > 0 {
			log.Printf("[scheduler] %d tagihan bulanan otomatis dibuat", n)
		}
		service.RunDailyReminders(app.DB, app.Cfg)
	}

	// Run shortly after startup, then every 6 hours.
	time.Sleep(5 * time.Second)
	runOnce()
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		runOnce()
	}
}
