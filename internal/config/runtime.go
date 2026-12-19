package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type PanelRuntimeConfig struct {
	HTTPSAddr            string
	DatabaseURL          string
	TLSDir               string
	PanelHostname        string
	SMTPHost             string
	SMTPPort             int
	SMTPUsername         string
	SMTPPassword         string
	SMTPFrom             string
	SMTPTLSMode          string
	FileTransferDir      string
	FileUploadMaxBytes   int64
	SecretKeyFile        string
	PublicURL            string
	BillingWebhookURL    string
	BillingWebhookSecret string
	SiteWebhookFile      string
}

func PanelRuntimeConfigFromEnv() PanelRuntimeConfig {
	databaseURL := os.Getenv("NAKPANEL_DATABASE_URL")
	if databaseURL == "" {
		databaseURL = DefaultDatabaseURL
	}

	tlsDir := os.Getenv("NAKPANEL_TLS_DIR")
	if tlsDir == "" {
		tlsDir = PanelTLSDir
	}

	smtpPort, err := strconv.Atoi(strings.TrimSpace(os.Getenv("NAKPANEL_SMTP_PORT")))
	if err != nil || smtpPort <= 0 || smtpPort > 65535 {
		smtpPort = 587
	}
	tlsMode := strings.ToLower(strings.TrimSpace(os.Getenv("NAKPANEL_SMTP_TLS_MODE")))
	if tlsMode == "" {
		tlsMode = "starttls"
	}
	return PanelRuntimeConfig{
		HTTPSAddr:            fmt.Sprintf(":%d", PanelPort),
		DatabaseURL:          databaseURL,
		TLSDir:               tlsDir,
		PanelHostname:        strings.ToLower(strings.TrimSpace(os.Getenv("NAKPANEL_PANEL_HOSTNAME"))),
		SMTPHost:             strings.TrimSpace(os.Getenv("NAKPANEL_SMTP_HOST")),
		SMTPPort:             smtpPort,
		SMTPUsername:         strings.TrimSpace(os.Getenv("NAKPANEL_SMTP_USERNAME")),
		SMTPPassword:         os.Getenv("NAKPANEL_SMTP_PASSWORD"),
		SMTPFrom:             strings.TrimSpace(os.Getenv("NAKPANEL_SMTP_FROM")),
		SMTPTLSMode:          tlsMode,
		FileTransferDir:      firstConfigured(os.Getenv("NAKPANEL_FILE_TRANSFER_DIR"), FileTransferDir),
		FileUploadMaxBytes:   positiveInt64(os.Getenv("NAKPANEL_FILE_UPLOAD_MAX_BYTES"), DefaultFileUploadMaxBytes),
		SecretKeyFile:        firstConfigured(os.Getenv("NAKPANEL_SECRET_KEY_FILE"), DefaultSecretKeyFile),
		PublicURL:            strings.TrimRight(strings.TrimSpace(os.Getenv("NAKPANEL_PUBLIC_URL")), "/"),
		BillingWebhookURL:    strings.TrimSpace(os.Getenv("NAKPANEL_BILLING_WEBHOOK_URL")),
		BillingWebhookSecret: os.Getenv("NAKPANEL_BILLING_WEBHOOK_SECRET"),
		SiteWebhookFile:      strings.TrimSpace(os.Getenv("NAKPANEL_SITE_WEBHOOK_FILE")),
	}
}

func firstConfigured(value, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}

func positiveInt64(value string, fallback int64) int64 {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

// InternalPHPVersionFromEnv selects the interpreter for panel-owned tools.
func InternalPHPVersionFromEnv() (string, error) {
	version := strings.TrimSpace(os.Getenv("NAKPANEL_INTERNAL_PHP_VERSION"))
	if version == "" {
		return "8.5", nil
	}
	if version != "8.5" {
		return "", fmt.Errorf("NAKPANEL_INTERNAL_PHP_VERSION must be 8.5")
	}
	return version, nil
}
