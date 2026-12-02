package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	AppName             string
	AppPort             string
	AppEnv              string
	AppSecret           string
	DBHost              string
	DBPort              string
	DBUser              string
	DBPass              string
	DBName              string
	MaxUploadMB         int64
	WAProvider          string
	WAAPIURL            string
	WAAPIToken          string
	WAReminderEnabled   bool
	PaymentProvider     string
	PaymentServerKey    string
	PaymentClientKey    string
	PaymentWebhookSecret string
}

func Load() *Config {
	_ = godotenv.Load()

	maxUpload, err := strconv.ParseInt(getEnv("MAX_UPLOAD_MB", "5"), 10, 64)
	if err != nil || maxUpload <= 0 {
		maxUpload = 5
	}

	return &Config{
		AppName:             getEnv("APP_NAME", "Smart Kos"),
		AppPort:             getEnv("APP_PORT", "8080"),
		AppEnv:              getEnv("APP_ENV", "development"),
		AppSecret:           getEnv("APP_SECRET", "smartkos-dev-secret"),
		DBHost:              getEnv("DB_HOST", "127.0.0.1"),
		DBPort:              getEnv("DB_PORT", "3306"),
		DBUser:              getEnv("DB_USER", "root"),
		DBPass:              getEnv("DB_PASS", ""),
		DBName:              getEnv("DB_NAME", "smart_kos"),
		MaxUploadMB:         maxUpload,
		WAProvider:          getEnv("WA_PROVIDER", "mock"),
		WAAPIURL:            getEnv("WA_API_URL", "https://api.fonnte.com/send"),
		WAAPIToken:          getEnv("WA_API_TOKEN", ""),
		WAReminderEnabled:   getEnv("WA_REMINDER_ENABLED", "true") == "true",
		PaymentProvider:     getEnv("PAYMENT_PROVIDER", "manual"),
		PaymentServerKey:    getEnv("PAYMENT_SERVER_KEY", ""),
		PaymentClientKey:    getEnv("PAYMENT_CLIENT_KEY", ""),
		PaymentWebhookSecret: getEnv("PAYMENT_WEBHOOK_SECRET", ""),
	}
}

func (c *Config) DSN(withDB bool) string {
	dbPart := ""
	if withDB {
		dbPart = c.DBName
	}
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&loc=Local&multiStatements=true&charset=utf8mb4",
		c.DBUser, c.DBPass, c.DBHost, c.DBPort, dbPart)
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
