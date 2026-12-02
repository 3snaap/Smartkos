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

func (a *App) AdminDashboard(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	monthEnd := monthStart.AddDate(0, 1, -1)

	summary, _ := service.GetFinanceSummary(a.DB, monthStart, monthEnd)

	var totalRooms, availableRooms, occupiedRooms, openTickets, pendingBookings, pendingProofs int
	_ = a.DB.Get(&totalRooms, `SELECT COUNT(*) FROM rooms`)
	_ = a.DB.Get(&availableRooms, `SELECT COUNT(*) FROM rooms WHERE status = 'available'`)
	_ = a.DB.Get(&occupiedRooms, `SELECT COUNT(*) FROM rooms WHERE status = 'occupied'`)
	_ = a.DB.Get(&openTickets, `SELECT COUNT(*) FROM maintenance_tickets WHERE status IN ('masuk', 'diproses')`)
	_ = a.DB.Get(&pendingBookings, `SELECT COUNT(*) FROM bookings WHERE status = 'pending'`)
	_ = a.DB.Get(&pendingProofs, `SELECT COUNT(*) FROM payments WHERE status = 'pending'`)

	var dueInvoices []model.Invoice
	_ = a.DB.Select(&dueInvoices, `
		SELECT i.*, t.full_name AS tenant_name, t.phone AS tenant_phone, r.room_number
		FROM invoices i
		JOIN tenants t ON t.id = i.tenant_id
		JOIN rooms r ON r.id = i.room_id
		WHERE i.status IN ('unpaid', 'overdue', 'partial', 'waiting_verification')
		ORDER BY i.due_date ASC LIMIT 8`)

	a.Ren.Render(w, r, "admin/dashboard.html", map[string]any{
		"Summary":         summary,
		"TotalRooms":      totalRooms,
		"AvailableRooms":  availableRooms,
		"OccupiedRooms":   occupiedRooms,
		"OpenTickets":     openTickets,
		"PendingBookings": pendingBookings,
		"PendingProofs":   pendingProofs,
		"DueInvoices":     dueInvoices,
	})
}

func (a *App) AdminRooms(w http.ResponseWriter, r *http.Request) {
	var rooms []model.Room
	_ = a.DB.Select(&rooms, `
		SELECT r.*,
		COALESCE((SELECT rp.photo_path FROM room_photos rp WHERE rp.room_id = r.id ORDER BY rp.is_cover DESC, rp.id ASC LIMIT 1), '') AS cover_photo,
		COALESCE((SELECT t.full_name FROM tenants t WHERE t.room_id = r.id AND t.is_active = 1 LIMIT 1), '') AS tenant_name
		FROM rooms r
		ORDER BY r.room_number ASC`)

	var bookings []model.Booking
	_ = a.DB.Select(&bookings, `
		SELECT b.*, r.room_number
		FROM bookings b
		JOIN rooms r ON r.id = b.room_id
		WHERE b.status IN ('pending', 'confirmed')
		ORDER BY b.created_at DESC`)

	var activeTenants []model.Tenant
	_ = a.DB.Select(&activeTenants, `
		SELECT t.*, r.room_number
		FROM tenants t
		JOIN rooms r ON r.id = t.room_id
		WHERE t.is_active = 1
		ORDER BY r.room_number ASC`)

	var guests []model.GuestLog
	_ = a.DB.Select(&guests, `
		SELECT g.*, r.room_number, t.full_name AS tenant_name
		FROM guest_logs g
		JOIN rooms r ON r.id = g.room_id
		JOIN tenants t ON t.id = g.tenant_id
		ORDER BY g.created_at DESC LIMIT 20`)

	a.Ren.Render(w, r, "admin/rooms.html", map[string]any{
		"Rooms":         rooms,
		"Bookings":      bookings,
		"ActiveTenants": activeTenants,
		"Guests":        guests,
	})
}

func (a *App) AdminCreateRoom(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	if err := r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20); err != nil {
		redirectWithFlash(w, r, "/admin/rooms", "err", "Gagal membaca form upload.")
		return
	}

	roomNumber := strings.TrimSpace(r.FormValue("room_number"))
	floor := strings.TrimSpace(r.FormValue("floor"))
	price, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("price_monthly")), 10, 64)
	deposit, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("deposit_amount")), 10, 64)
	facilities := strings.TrimSpace(r.FormValue("facilities"))
	description := strings.TrimSpace(r.FormValue("description"))

	if roomNumber == "" || price <= 0 {
		redirectWithFlash(w, r, "/admin/rooms", "err", "Nomor kamar dan harga sewa wajib diisi.")
		return
	}

	res, err := a.DB.Exec(`
		INSERT INTO rooms (room_number, floor, price_monthly, deposit_amount, facilities, description, status)
		VALUES (?, ?, ?, ?, ?, ?, 'available')`,
		roomNumber, floor, price, deposit, facilities, description)
	if err != nil {
		redirectWithFlash(w, r, "/admin/rooms", "err", "Nomor kamar sudah ada atau gagal disimpan.")
		return
	}
	roomID, _ := res.LastInsertId()

	if photoPath, err := SaveUploadedImage(r, "photo", "rooms", false, a.Cfg.MaxUploadMB); err == nil && photoPath != "" {
		_, _ = a.DB.Exec(`INSERT INTO room_photos (room_id, photo_path, is_cover, sort_order) VALUES (?, ?, 1, 0)`, roomID, photoPath)
	}

	middleware.RecordAudit(a.DB, &u.ID, "create_room", "room", roomID, "Tambah kamar "+roomNumber, middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/rooms", "ok", "Kamar "+roomNumber+" berhasil ditambahkan.")
}

func (a *App) AdminRoomDetail(w http.ResponseWriter, r *http.Request) {
	roomID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	var room model.Room
	if err := a.DB.Get(&room, `SELECT * FROM rooms WHERE id = ?`, roomID); err != nil {
		http.NotFound(w, r)
		return
	}

	var photos []model.RoomPhoto
	_ = a.DB.Select(&photos, `SELECT * FROM room_photos WHERE room_id = ? ORDER BY is_cover DESC, sort_order ASC`, roomID)

	var activeTenant model.Tenant
	hasTenant := a.DB.Get(&activeTenant, `SELECT t.*, r.room_number FROM tenants t JOIN rooms r ON r.id = t.room_id WHERE t.room_id = ? AND t.is_active = 1 LIMIT 1`, roomID) == nil

	var ticketHistory []model.MaintenanceTicket
	_ = a.DB.Select(&ticketHistory, `
		SELECT m.*, r.room_number
		FROM maintenance_tickets m
		JOIN rooms r ON r.id = m.room_id
		WHERE m.room_id = ? ORDER BY m.created_at DESC`, roomID)

	a.Ren.Render(w, r, "admin/room_detail.html", map[string]any{
		"Room":          room,
		"Photos":        photos,
		"HasTenant":     hasTenant,
		"Tenant":        activeTenant,
		"TicketHistory": ticketHistory,
	})
}

func (a *App) AdminUpdateRoom(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	roomID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20)

	price, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("price_monthly")), 10, 64)
	deposit, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("deposit_amount")), 10, 64)
	floor := strings.TrimSpace(r.FormValue("floor"))
	facilities := strings.TrimSpace(r.FormValue("facilities"))
	description := strings.TrimSpace(r.FormValue("description"))
	status := strings.TrimSpace(r.FormValue("status"))

	_, err := a.DB.Exec(`
		UPDATE rooms SET floor = ?, price_monthly = ?, deposit_amount = ?, facilities = ?, description = ?, status = ?
		WHERE id = ?`, floor, price, deposit, facilities, description, status, roomID)
	if err != nil {
		redirectWithFlash(w, r, fmt.Sprintf("/admin/rooms/%d", roomID), "err", "Gagal memperbarui kamar.")
		return
	}

	if photoPath, err := SaveUploadedImage(r, "photo", "rooms", false, a.Cfg.MaxUploadMB); err == nil && photoPath != "" {
		_, _ = a.DB.Exec(`INSERT INTO room_photos (room_id, photo_path, is_cover, sort_order) VALUES (?, ?, 0, 1)`, roomID, photoPath)
	}

	middleware.RecordAudit(a.DB, &u.ID, "update_room", "room", roomID, fmt.Sprintf("Update kamar #%d", roomID), middleware.ClientIP(r))
	redirectWithFlash(w, r, fmt.Sprintf("/admin/rooms/%d", roomID), "ok", "Data kamar diperbarui.")
}

func (a *App) AdminBookingAction(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	bookingID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	action := r.FormValue("action")

	if action == "confirm" || action == "cancel" {
		status := "confirmed"
		if action == "cancel" {
			status = "cancelled"
		}
		_, _ = a.DB.Exec(`UPDATE bookings SET status = ? WHERE id = ?`, status, bookingID)
		middleware.RecordAudit(a.DB, &u.ID, "booking_"+action, "booking", bookingID, "Update status booking menjadi "+status, middleware.ClientIP(r))
	}
	redirectWithFlash(w, r, "/admin/rooms", "ok", "Status booking diperbarui.")
}

func (a *App) AdminCheckinPage(w http.ResponseWriter, r *http.Request) {
	var rooms []model.Room
	_ = a.DB.Select(&rooms, `SELECT * FROM rooms WHERE status = 'available' ORDER BY room_number ASC`)

	prefillRoomID := r.URL.Query().Get("room_id")
	prefillName := r.URL.Query().Get("name")
	prefillPhone := r.URL.Query().Get("phone")
	bookingID := r.URL.Query().Get("booking_id")

	a.Ren.Render(w, r, "admin/checkin.html", map[string]any{
		"Rooms":         rooms,
		"PrefillRoomID": prefillRoomID,
		"PrefillName":   prefillName,
		"PrefillPhone":  prefillPhone,
		"BookingID":     bookingID,
		"Today":         time.Now().Format("2006-01-02"),
	})
}

func (a *App) AdminCheckinPost(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	if err := r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20); err != nil {
		redirectWithFlash(w, r, "/admin/checkin", "err", "Gagal membaca form check-in.")
		return
	}

	roomID, _ := strconv.ParseInt(r.FormValue("room_id"), 10, 64)
	fullName := strings.TrimSpace(r.FormValue("full_name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	password := strings.TrimSpace(r.FormValue("password"))
	if password == "" {
		password = "123456"
	}
	ktpNumber := strings.TrimSpace(r.FormValue("ktp_number"))
	emName := strings.TrimSpace(r.FormValue("emergency_contact_name"))
	emRel := strings.TrimSpace(r.FormValue("emergency_contact_relation"))
	emPhone := strings.TrimSpace(r.FormValue("emergency_contact_phone"))
	plate := strings.TrimSpace(r.FormValue("vehicle_plate"))
	vType := strings.TrimSpace(r.FormValue("vehicle_type"))
	checkinStr := strings.TrimSpace(r.FormValue("checkin_date"))
	agreed := r.FormValue("rules_agreed") == "1"
	bookingID, _ := strconv.ParseInt(r.FormValue("booking_id"), 10, 64)

	if roomID == 0 || fullName == "" || phone == "" || checkinStr == "" {
		redirectWithFlash(w, r, "/admin/checkin", "err", "Kamar, nama penghuni, nomor HP, dan tanggal masuk wajib diisi.")
		return
	}
	checkinDate, err := time.Parse("2006-01-02", checkinStr)
	if err != nil {
		redirectWithFlash(w, r, "/admin/checkin", "err", "Tanggal masuk tidak valid.")
		return
	}

	var room model.Room
	if err := a.DB.Get(&room, `SELECT * FROM rooms WHERE id = ?`, roomID); err != nil || room.Status != "available" {
		redirectWithFlash(w, r, "/admin/checkin", "err", "Kamar tidak tersedia.")
		return
	}

	ktpPath, err := SaveUploadedImage(r, "ktp_photo", "ktp", true, a.Cfg.MaxUploadMB)
	if err != nil {
		redirectWithFlash(w, r, "/admin/checkin", "err", "Upload foto KTP gagal: "+err.Error())
		return
	}

	// Reuse existing inactive tenant user account or create new user account.
	var userID int64
	var existingUser model.User
	if err := a.DB.Get(&existingUser, `SELECT * FROM users WHERE phone = ? LIMIT 1`, phone); err == nil {
		userID = existingUser.ID
		_, _ = a.DB.Exec(`UPDATE users SET name = ?, is_active = 1 WHERE id = ?`, fullName, userID)
	} else {
		hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		res, err := a.DB.Exec(`INSERT INTO users (name, phone, password_hash, role, is_active) VALUES (?, ?, ?, 'tenant', 1)`,
			fullName, phone, string(hash))
		if err != nil {
			redirectWithFlash(w, r, "/admin/checkin", "err", "Gagal membuat akun login penghuni: nomor HP mungkin sudah dipakai.")
			return
		}
		userID, _ = res.LastInsertId()
	}

	billingDay := checkinDate.Day()
	if billingDay > 28 {
		billingDay = 28
	}

	var agreedAt any = nil
	if agreed {
		agreedAt = time.Now()
	}

	res, err := a.DB.Exec(`
		INSERT INTO tenants (user_id, room_id, full_name, phone, ktp_number, ktp_photo_path,
			emergency_contact_name, emergency_contact_relation, emergency_contact_phone,
			vehicle_plate, vehicle_type, rules_agreed_at, checkin_date, billing_day, deposit_held, deposit_status, is_active)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 'none', 1)`,
		userID, roomID, fullName, phone, ktpNumber, ktpPath,
		emName, emRel, emPhone, plate, vType, agreedAt, checkinDate.Format("2006-01-02"), billingDay)
	if err != nil {
		redirectWithFlash(w, r, "/admin/checkin", "err", "Gagal menyimpan data penghuni.")
		return
	}
	tenantID, _ := res.LastInsertId()

	_, _ = a.DB.Exec(`UPDATE rooms SET status = 'occupied' WHERE id = ?`, roomID)
	if bookingID > 0 {
		_, _ = a.DB.Exec(`UPDATE bookings SET status = 'converted' WHERE id = ?`, bookingID)
	}

	var tenant model.Tenant
	_ = a.DB.Get(&tenant, `SELECT t.*, r.room_number FROM tenants t JOIN rooms r ON r.id = t.room_id WHERE t.id = ?`, tenantID)
	_ = service.CreateInitialCheckinInvoice(a.DB, tenant, room.PriceMonthly, room.DepositAmount)

	middleware.RecordAudit(a.DB, &u.ID, "checkin_tenant", "tenant", tenantID, fmt.Sprintf("Check-in %s ke kamar %s", fullName, room.RoomNumber), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/billing", "ok", fmt.Sprintf("Check-in %s berhasil dan tagihan pertama telah dibuat (PIN login awal: %s).", fullName, password))
}

func (a *App) AdminTenantDetail(w http.ResponseWriter, r *http.Request) {
	tenantID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var tenant model.Tenant
	if err := a.DB.Get(&tenant, `SELECT t.*, r.room_number FROM tenants t JOIN rooms r ON r.id = t.room_id WHERE t.id = ?`, tenantID); err != nil {
		http.NotFound(w, r)
		return
	}
	a.Ren.Render(w, r, "admin/tenant_detail.html", map[string]any{
		"Tenant": tenant,
	})
}

func (a *App) AdminUpdateTenant(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	tenantID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = r.ParseMultipartForm(a.Cfg.MaxUploadMB << 20)

	ktpNumber := strings.TrimSpace(r.FormValue("ktp_number"))
	emName := strings.TrimSpace(r.FormValue("emergency_contact_name"))
	emRel := strings.TrimSpace(r.FormValue("emergency_contact_relation"))
	emPhone := strings.TrimSpace(r.FormValue("emergency_contact_phone"))
	plate := strings.TrimSpace(r.FormValue("vehicle_plate"))
	vType := strings.TrimSpace(r.FormValue("vehicle_type"))

	_, _ = a.DB.Exec(`
		UPDATE tenants SET ktp_number = ?, emergency_contact_name = ?, emergency_contact_relation = ?,
		emergency_contact_phone = ?, vehicle_plate = ?, vehicle_type = ?
		WHERE id = ?`, ktpNumber, emName, emRel, emPhone, plate, vType, tenantID)

	if ktpPath, err := SaveUploadedImage(r, "ktp_photo", "ktp", true, a.Cfg.MaxUploadMB); err == nil && ktpPath != "" {
		_, _ = a.DB.Exec(`UPDATE tenants SET ktp_photo_path = ? WHERE id = ?`, ktpPath, tenantID)
	}

	middleware.RecordAudit(a.DB, &u.ID, "update_tenant", "tenant", tenantID, fmt.Sprintf("Update data RT/RW penghuni #%d", tenantID), middleware.ClientIP(r))
	redirectWithFlash(w, r, fmt.Sprintf("/admin/tenants/%d", tenantID), "ok", "Data keamanan penghuni diperbarui.")
}

func (a *App) AdminCheckoutTenant(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	tenantID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	depStatus := r.FormValue("deposit_status")
	if depStatus != "refunded" && depStatus != "deducted" {
		depStatus = "refunded"
	}

	var t model.Tenant
	if err := a.DB.Get(&t, `SELECT * FROM tenants WHERE id = ?`, tenantID); err != nil {
		redirectWithFlash(w, r, "/admin/rooms", "err", "Penghuni tidak ditemukan.")
		return
	}

	_, _ = a.DB.Exec(`UPDATE tenants SET is_active = 0, checkout_date = CURDATE(), deposit_status = ? WHERE id = ?`, depStatus, tenantID)
	_, _ = a.DB.Exec(`UPDATE rooms SET status = 'available' WHERE id = ?`, t.RoomID)
	_, _ = a.DB.Exec(`UPDATE users SET is_active = 0 WHERE id = ?`, t.UserID)

	middleware.RecordAudit(a.DB, &u.ID, "checkout_tenant", "tenant", tenantID, fmt.Sprintf("Check-out %s (deposit: %s)", t.FullName, depStatus), middleware.ClientIP(r))
	redirectWithFlash(w, r, "/admin/rooms", "ok", fmt.Sprintf("%s telah check-out. Kamar kembali tersedia.", t.FullName))
}

func (a *App) AdminGuestAction(w http.ResponseWriter, r *http.Request) {
	u := middleware.CurrentUser(r)
	guestID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	status := r.FormValue("status")
	if status == "approved" || status == "checked_out" {
		if status == "checked_out" {
			_, _ = a.DB.Exec(`UPDATE guest_logs SET status = ?, checkout_at = NOW() WHERE id = ?`, status, guestID)
		} else {
			_, _ = a.DB.Exec(`UPDATE guest_logs SET status = ? WHERE id = ?`, status, guestID)
		}
		middleware.RecordAudit(a.DB, &u.ID, "update_guest_log", "guest_log", guestID, "Update status tamu menjadi "+status, middleware.ClientIP(r))
	}
	redirectWithFlash(w, r, "/admin/rooms", "ok", "Status tamu diperbarui.")
}
