package config

import (
	"testing"
	"time"
)

func validConfig() *Config {
	return &Config{
		ElToqueAPIKey:       "eltoque-key",
		DatabasePath:        "./data/test.db",
		HTTPAddr:            ":8080",
		FetchInterval:       time.Minute,
		SampleSize:          25,
		Retention:           24 * time.Hour,
		SuperadminUsername:  "admin",
		SuperadminPassword:  "password",
		APISecretPepper:     "pepper",
		AdminSessionTTL:     time.Hour,
		RateLimitPerMinute:  60,
		RateLimitBurst:      60,
		QvaPayBaseURL:       "https://api.qvapay.com",
		QvaPayFetchInterval: time.Minute,
	}
}

func TestEnabledPlatforms(t *testing.T) {
	cfg := validConfig()
	if platforms := cfg.EnabledPlatforms(); len(platforms) != 1 || platforms[0] != "eltoque" {
		t.Fatalf("platforms = %v", platforms)
	}

	cfg.QvaPayEnabled = true
	platforms := cfg.EnabledPlatforms()
	if len(platforms) != 2 || platforms[0] != "eltoque" || platforms[1] != "qvapay" {
		t.Fatalf("platforms = %v", platforms)
	}
}

func TestValidateQvaPayCredentialsPair(t *testing.T) {
	cases := []struct {
		name    string
		appID   string
		secret  string
		enabled bool
		wantErr bool
	}{
		{name: "disabled empty", enabled: false},
		{name: "enabled empty", enabled: true},
		{name: "only app id", appID: "id", enabled: false, wantErr: true},
		{name: "only secret", secret: "secret", enabled: false, wantErr: true},
		{name: "both", appID: "id", secret: "secret", enabled: true},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			cfg := validConfig()
			cfg.QvaPayEnabled = test.enabled
			cfg.QvaPayAppID = test.appID
			cfg.QvaPayAppSecret = test.secret

			err := cfg.Validate()
			if test.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestLoadQvaPayDerivation(t *testing.T) {
	t.Chdir(t.TempDir())

	setBaseEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("ELTOQUE_API_KEY", "eltoque-key")
		t.Setenv("DATABASE_PATH", "./test.db")
		t.Setenv("SUPERADMIN_USERNAME", "admin")
		t.Setenv("SUPERADMIN_PASSWORD", "password")
		t.Setenv("SUPERADMIN_PASSWORD_HASH", "")
		t.Setenv("API_SECRET_PEPPER", "pepper")
		t.Setenv("QVAPAY_APP_ID", "app-id")
		t.Setenv("QVAPAY_APP_SECRET", "app-secret")
		t.Setenv("QVAPAY_ENABLED", "")
	}

	t.Run("auto enabled with credentials", func(t *testing.T) {
		setBaseEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !cfg.QvaPayEnabled {
			t.Fatal("QvaPay should be enabled")
		}
		if platforms := cfg.EnabledPlatforms(); len(platforms) != 2 || platforms[1] != "qvapay" {
			t.Fatalf("platforms = %v", platforms)
		}
	})

	t.Run("explicit disabled", func(t *testing.T) {
		setBaseEnv(t)
		t.Setenv("QVAPAY_ENABLED", "false")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.QvaPayEnabled {
			t.Fatal("QvaPay should be disabled")
		}
		if platforms := cfg.EnabledPlatforms(); len(platforms) != 1 || platforms[0] != "eltoque" {
			t.Fatalf("platforms = %v", platforms)
		}
	})
}

func TestValidateQvaPayURLAndInterval(t *testing.T) {
	cfg := validConfig()
	cfg.QvaPayEnabled = true
	cfg.QvaPayAppID = "id"
	cfg.QvaPayAppSecret = "secret"
	cfg.QvaPayBaseURL = "not a url"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected invalid URL error")
	}

	cfg.QvaPayBaseURL = "https://api.qvapay.com"
	cfg.QvaPayFetchInterval = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected invalid interval error")
	}
}
