package model

import (
	"database/sql"
	"time"
)

type KosSetting struct {
	ID                int       `db:"id"`
	KosName           string    `db:"kos_name"`
	Address           string    `db:"address"`
	AdminWhatsapp     string    `db:"admin_whatsapp"`
	BankName          string    `db:"bank_name"`
	BankAccountNumber string    `db:"bank_account_number"`
	BankAccountHolder string    `db:"bank_account_holder"`
	QRISImagePath     string    `db:"qris_image_path"`
	LateFeePerDay     int64     `db:"late_fee_per_day"`
	LateFeeGraceDays  int       `db:"late_fee_grace_days"`
	KosRules          string    `db:"kos_rules"`
	UpdatedAt         time.Time `db:"updated_at"`
}

type User struct {
	ID           int64     `db:"id"`
	Name         string    `db:"name"`
	Phone        string    `db:"phone"`
	PasswordHash string    `db:"password_hash"`
	Role         string    `db:"role"`
	IsActive     bool      `db:"is_active"`
	CreatedAt    time.Time `db:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"`
}

type Room struct {
	ID            int64     `db:"id"`
	RoomNumber    string    `db:"room_number"`
	Floor         string    `db:"floor"`
	PriceMonthly  int64     `db:"price_monthly"`
	DepositAmount int64     `db:"deposit_amount"`
	Facilities    string    `db:"facilities"`
	Description   string    `db:"description"`
	Status        string    `db:"status"`
	CreatedAt     time.Time `db:"created_at"`
	UpdatedAt     time.Time `db:"updated_at"`
	CoverPhoto    string    `db:"cover_photo"`
	TenantName    string    `db:"tenant_name"`
}

type RoomPhoto struct {
	ID        int64     `db:"id"`
	RoomID    int64     `db:"room_id"`
	PhotoPath string    `db:"photo_path"`
	IsCover   bool      `db:"is_cover"`
	SortOrder int       `db:"sort_order"`
	CreatedAt time.Time `db:"created_at"`
}

type Booking struct {
	ID                 int64     `db:"id"`
	RoomID             int64     `db:"room_id"`
	RoomNumber         string    `db:"room_number"`
	ApplicantName      string    `db:"applicant_name"`
	ApplicantPhone     string    `db:"applicant_phone"`
	PlannedCheckinDate time.Time `db:"planned_checkin_date"`
	Notes              string    `db:"notes"`
	Status             string    `db:"status"`
	CreatedAt          time.Time `db:"created_at"`
}

type Tenant struct {
	ID                       int64        `db:"id"`
	UserID                   int64        `db:"user_id"`
	RoomID                   int64        `db:"room_id"`
	RoomNumber               string       `db:"room_number"`
	FullName                 string       `db:"full_name"`
	Phone                    string       `db:"phone"`
	KTPNumber                string       `db:"ktp_number"`
	KTPPhotoPath             string       `db:"ktp_photo_path"`
	EmergencyContactName     string       `db:"emergency_contact_name"`
	EmergencyContactRelation string       `db:"emergency_contact_relation"`
	EmergencyContactPhone    string       `db:"emergency_contact_phone"`
	VehiclePlate             string       `db:"vehicle_plate"`
	VehicleType              string       `db:"vehicle_type"`
	RulesAgreedAt            sql.NullTime `db:"rules_agreed_at"`
	CheckinDate              time.Time    `db:"checkin_date"`
	BillingDay               int          `db:"billing_day"`
	DepositHeld              int64        `db:"deposit_held"`
	DepositStatus            string       `db:"deposit_status"`
	CheckoutDate             sql.NullTime `db:"checkout_date"`
	IsActive                 bool         `db:"is_active"`
	CreatedAt                time.Time    `db:"created_at"`
}

type GuestLog struct {
	ID          int64        `db:"id"`
	TenantID    int64        `db:"tenant_id"`
	RoomID      int64        `db:"room_id"`
	RoomNumber  string       `db:"room_number"`
	TenantName  string       `db:"tenant_name"`
	GuestName   string       `db:"guest_name"`
	GuestIDNote string       `db:"guest_id_note"`
	CheckinAt   time.Time    `db:"checkin_at"`
	CheckoutAt  sql.NullTime `db:"checkout_at"`
	Notes       string       `db:"notes"`
	Status      string       `db:"status"`
	CreatedAt   time.Time    `db:"created_at"`
}

type Invoice struct {
	ID                   int64        `db:"id"`
	InvoiceNumber        string       `db:"invoice_number"`
	TenantID             int64        `db:"tenant_id"`
	TenantName           string       `db:"tenant_name"`
	TenantPhone          string       `db:"tenant_phone"`
	RoomID               int64        `db:"room_id"`
	RoomNumber           string       `db:"room_number"`
	PeriodStart          time.Time    `db:"period_start"`
	PeriodEnd            time.Time    `db:"period_end"`
	DueDate              time.Time    `db:"due_date"`
	Subtotal             int64        `db:"subtotal"`
	LateFee              int64        `db:"late_fee"`
	TotalAmount          int64        `db:"total_amount"`
	PaidAmount           int64        `db:"paid_amount"`
	Status               string       `db:"status"`
	LastReminderSentAt   sql.NullTime `db:"last_reminder_sent_at"`
	CreatedAt            time.Time    `db:"created_at"`
	RemainingAmount      int64        `db:"-"`
}

type InvoiceItem struct {
	ID          int64  `db:"id"`
	InvoiceID   int64  `db:"invoice_id"`
	ItemType    string `db:"item_type"`
	Description string `db:"description"`
	Amount      int64  `db:"amount"`
}

type Payment struct {
	ID               int64          `db:"id"`
	InvoiceID        int64          `db:"invoice_id"`
	InvoiceNumber    string         `db:"invoice_number"`
	TenantName       string         `db:"tenant_name"`
	RoomNumber       string         `db:"room_number"`
	Amount           int64          `db:"amount"`
	Channel          string         `db:"channel"`
	ProofPhotoPath   string         `db:"proof_photo_path"`
	GatewayRef       string         `db:"gateway_ref"`
	Status           string         `db:"status"`
	ReceivedByUserID sql.NullInt64  `db:"received_by_user_id"`
	ReceivedByName   sql.NullString `db:"received_by_name"`
	PaidAt           time.Time      `db:"paid_at"`
	Notes            string         `db:"notes"`
	ReceiptID        sql.NullInt64  `db:"receipt_id"`
	ReceiptNumber    sql.NullString `db:"receipt_number"`
}

type Receipt struct {
	ID            int64     `db:"id"`
	ReceiptNumber string    `db:"receipt_number"`
	PaymentID     int64     `db:"payment_id"`
	IssuedAt      time.Time `db:"issued_at"`
	SnapshotJSON  string    `db:"snapshot_json"`
}

type ReceiptSnapshot struct {
	ReceiptNumber string `json:"receipt_number"`
	InvoiceNumber string `json:"invoice_number"`
	KosName       string `json:"kos_name"`
	KosAddress    string `json:"kos_address"`
	TenantName    string `json:"tenant_name"`
	TenantPhone   string `json:"tenant_phone"`
	RoomNumber    string `json:"room_number"`
	PeriodText    string `json:"period_text"`
	Amount        int64  `json:"amount"`
	Channel       string `json:"channel"`
	ReceivedBy    string `json:"received_by"`
	PaidAt        string `json:"paid_at"`
	Notes         string `json:"notes"`
}

type CashHandover struct {
	ID           int64          `db:"id"`
	GuardUserID  int64          `db:"guard_user_id"`
	GuardName    string         `db:"guard_name"`
	OwnerUserID  sql.NullInt64  `db:"owner_user_id"`
	OwnerName    sql.NullString `db:"owner_name"`
	Amount       int64          `db:"amount"`
	HandoverDate time.Time      `db:"handover_date"`
	Notes        string         `db:"notes"`
	Status       string         `db:"status"`
	ConfirmedAt  sql.NullTime   `db:"confirmed_at"`
}

type Expense struct {
	ID               int64          `db:"id"`
	RoomID           sql.NullInt64  `db:"room_id"`
	RoomNumber       sql.NullString `db:"room_number"`
	Category         string         `db:"category"`
	Description      string         `db:"description"`
	Amount           int64          `db:"amount"`
	ReceiptPhotoPath string         `db:"receipt_photo_path"`
	ExpenseDate      time.Time      `db:"expense_date"`
	RecordedByUserID int64          `db:"recorded_by_user_id"`
	RecordedByName   string         `db:"recorded_by_name"`
	CreatedAt        time.Time      `db:"created_at"`
}

type MaintenanceTicket struct {
	ID                int64          `db:"id"`
	RoomID            int64          `db:"room_id"`
	RoomNumber        string         `db:"room_number"`
	TenantID          sql.NullInt64  `db:"tenant_id"`
	TenantName        sql.NullString `db:"tenant_name"`
	Title             string         `db:"title"`
	Description       string         `db:"description"`
	PhotoPath         string         `db:"photo_path"`
	Status            string         `db:"status"`
	AdminNotes        string         `db:"admin_notes"`
	ResolvedPhotoPath string         `db:"resolved_photo_path"`
	ExpenseID         sql.NullInt64  `db:"expense_id"`
	CreatedAt         time.Time      `db:"created_at"`
	UpdatedAt         time.Time      `db:"updated_at"`
}

type Announcement struct {
	ID              int64     `db:"id"`
	Title           string    `db:"title"`
	Content         string    `db:"content"`
	Category        string    `db:"category"`
	IsPinned        bool      `db:"is_pinned"`
	CreatedByUserID int64     `db:"created_by_user_id"`
	CreatedByName   string    `db:"created_by_name"`
	PublishedAt     time.Time `db:"published_at"`
}

type WhatsAppLog struct {
	ID               int64         `db:"id"`
	TenantID         sql.NullInt64 `db:"tenant_id"`
	InvoiceID        sql.NullInt64 `db:"invoice_id"`
	Phone            string        `db:"phone"`
	MessageType      string        `db:"message_type"`
	Payload          string        `db:"payload"`
	Status           string        `db:"status"`
	ProviderResponse string        `db:"provider_response"`
	SentAt           time.Time     `db:"sent_at"`
}

type AuditLog struct {
	ID         int64          `db:"id"`
	UserID     sql.NullInt64  `db:"user_id"`
	UserName   sql.NullString `db:"user_name"`
	Action     string         `db:"action"`
	EntityType string         `db:"entity_type"`
	EntityID   int64          `db:"entity_id"`
	Summary    string         `db:"summary"`
	IPAddress  string         `db:"ip_address"`
	CreatedAt  time.Time      `db:"created_at"`
}
