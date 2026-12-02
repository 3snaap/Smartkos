package database

import (
	"fmt"
	"os"
	"strings"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"golang.org/x/crypto/bcrypt"

	"smartkos/internal/config"
)

func ConnectAndMigrate(cfg *config.Config, migrationPath string) (*sqlx.DB, error) {
	// Ensure database exists first (helpful for fresh XAMPP installs).
	rootDB, err := sqlx.Open("mysql", cfg.DSN(false))
	if err != nil {
		return nil, fmt.Errorf("open mysql root: %w", err)
	}
	defer rootDB.Close()

	if err := rootDB.Ping(); err != nil {
		return nil, fmt.Errorf("ping mysql (pastikan XAMPP MySQL sudah aktif): %w", err)
	}

	_, err = rootDB.Exec(fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", cfg.DBName))
	if err != nil {
		return nil, fmt.Errorf("create database: %w", err)
	}

	db, err := sqlx.Connect("mysql", cfg.DSN(true))
	if err != nil {
		return nil, fmt.Errorf("connect database %s: %w", cfg.DBName, err)
	}

	sqlBytes, err := os.ReadFile(migrationPath)
	if err != nil {
		return nil, fmt.Errorf("read migration %s: %w", migrationPath, err)
	}

	// Execute statements sequentially after stripping leading SQL comment lines.
	statements := strings.Split(string(sqlBytes), ";")
	for _, stmt := range statements {
		var cleanLines []string
		for _, line := range strings.Split(stmt, "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "--") {
				continue
			}
			cleanLines = append(cleanLines, line)
		}
		trimmed := strings.TrimSpace(strings.Join(cleanLines, "\n"))
		if trimmed == "" {
			continue
		}
		if _, err := db.Exec(trimmed); err != nil {
			return nil, fmt.Errorf("run migration statement: %w\nSQL: %s", err, trimmed)
		}
	}

	if err := seedInitialData(db, cfg); err != nil {
		return nil, fmt.Errorf("seed initial data: %w", err)
	}

	return db, nil
}

func seedInitialData(db *sqlx.DB, cfg *config.Config) error {
	var settingsCount int
	if err := db.Get(&settingsCount, "SELECT COUNT(*) FROM kos_settings"); err != nil {
		return err
	}
	if settingsCount == 0 {
		defaultRules := "1. Tamu menginap wajib lapor melalui aplikasi atau penjaga kos.\n2. Dilarang membawa barang terlarang dan menjaga ketenangan setelah pukul 22.00.\n3. Pembayaran sewa dilakukan sesuai tanggal jatuh tempo masing-masing penghuni.\n4. Kerusakan fasilitas akibat kelalaian penghuni menjadi tanggung jawab penghuni."
		_, err := db.Exec(`
			INSERT INTO kos_settings (kos_name, address, admin_whatsapp, bank_name, bank_account_number, bank_account_holder, late_fee_per_day, late_fee_grace_days, kos_rules)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			cfg.AppName, "Jl. Contoh Nyaman No. 10", "628111111111", "BCA", "1234567890", "Pemilik Smart Kos", 10000, 3, defaultRules,
		)
		if err != nil {
			return err
		}
	}

	var userCount int
	if err := db.Get(&userCount, "SELECT COUNT(*) FROM users"); err != nil {
		return err
	}
	if userCount == 0 {
		ownerHash, err := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		guardHash, err := bcrypt.GenerateFromPassword([]byte("guard123"), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = db.Exec(`
			INSERT INTO users (name, phone, password_hash, role, is_active) VALUES
			('Pemilik Kos', '081111111111', ?, 'owner', 1),
			('Penjaga Kos', '082222222222', ?, 'guard', 1)`,
			string(ownerHash), string(guardHash),
		)
		if err != nil {
			return err
		}
	}

	return nil
}
