package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"smartkos/internal/model"
)

func (a *App) PublicCatalog(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("status")

	query := `
		SELECT r.*,
		COALESCE((SELECT rp.photo_path FROM room_photos rp WHERE rp.room_id = r.id ORDER BY rp.is_cover DESC, rp.sort_order ASC, rp.id ASC LIMIT 1), '') AS cover_photo
		FROM rooms r`
	var args []any
	if filter == "available" {
		query += ` WHERE r.status = 'available'`
	}
	query += ` ORDER BY CASE WHEN r.status = 'available' THEN 0 ELSE 1 END, r.room_number ASC`

	var rooms []model.Room
	_ = a.DB.Select(&rooms, query, args...)

	var availableCount, totalCount int
	_ = a.DB.Get(&totalCount, `SELECT COUNT(*) FROM rooms`)
	_ = a.DB.Get(&availableCount, `SELECT COUNT(*) FROM rooms WHERE status = 'available'`)

	var announcements []model.Announcement
	_ = a.DB.Select(&announcements, `
		SELECT a.*, u.name AS created_by_name
		FROM announcements a
		JOIN users u ON u.id = a.created_by_user_id
		WHERE a.is_pinned = 1
		ORDER BY a.published_at DESC LIMIT 3`)

	a.Ren.Render(w, r, "public/catalog.html", map[string]any{
		"Rooms":          rooms,
		"Filter":         filter,
		"TotalCount":     totalCount,
		"AvailableCount": availableCount,
		"Announcements":  announcements,
	})
}

func (a *App) PublicRoomDetail(w http.ResponseWriter, r *http.Request) {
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
	_ = a.DB.Select(&photos, `SELECT * FROM room_photos WHERE room_id = ? ORDER BY is_cover DESC, sort_order ASC, id ASC`, roomID)

	a.Ren.Render(w, r, "public/room_detail.html", map[string]any{
		"Room":   room,
		"Photos": photos,
	})
}

func (a *App) SubmitBooking(w http.ResponseWriter, r *http.Request) {
	roomID, err := strconv.ParseInt(r.FormValue("room_id"), 10, 64)
	if err != nil {
		redirectWithFlash(w, r, "/", "err", "Kamar tidak valid.")
		return
	}
	name := strings.TrimSpace(r.FormValue("applicant_name"))
	phone := strings.TrimSpace(r.FormValue("applicant_phone"))
	checkinStr := strings.TrimSpace(r.FormValue("planned_checkin_date"))
	notes := strings.TrimSpace(r.FormValue("notes"))

	if name == "" || phone == "" || checkinStr == "" {
		redirectWithFlash(w, r, fmt.Sprintf("/rooms/%d", roomID), "err", "Nama, nomor WA, dan rencana tanggal masuk wajib diisi.")
		return
	}
	checkinDate, err := time.Parse("2006-01-02", checkinStr)
	if err != nil {
		redirectWithFlash(w, r, fmt.Sprintf("/rooms/%d", roomID), "err", "Format tanggal masuk tidak valid.")
		return
	}

	var room model.Room
	if err := a.DB.Get(&room, `SELECT * FROM rooms WHERE id = ?`, roomID); err != nil || room.Status != "available" {
		redirectWithFlash(w, r, "/", "err", "Maaf, kamar ini sudah tidak tersedia untuk booking.")
		return
	}

	_, err = a.DB.Exec(`
		INSERT INTO bookings (room_id, applicant_name, applicant_phone, planned_checkin_date, notes, status)
		VALUES (?, ?, ?, ?, ?, 'pending')`,
		roomID, name, phone, checkinDate.Format("2006-01-02"), notes)
	if err != nil {
		redirectWithFlash(w, r, fmt.Sprintf("/rooms/%d", roomID), "err", "Gagal menyimpan booking.")
		return
	}

	redirectWithFlash(w, r, fmt.Sprintf("/rooms/%d", roomID), "ok", "Booking berhasil dikirim! Penjaga/Pemilik kos akan segera menghubungi Anda via WhatsApp.")
}
