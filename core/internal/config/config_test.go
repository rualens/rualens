package config

import "testing"

func TestLoadSMTP(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    SMTPConfig
		from    string
		wantErr bool
	}{
		{name: "disabled", env: map[string]string{}},
		{
			name: "starttls default",
			env:  map[string]string{"RUALENS_SMTP_HOST": "smtp.example.com", "RUALENS_SMTP_FROM": "dmarc@example.com"},
			want: SMTPConfig{Host: "smtp.example.com", Port: 587, TLS: SMTPStartTLS},
			from: "<dmarc@example.com>",
		},
		{
			name: "implicit tls",
			env: map[string]string{
				"RUALENS_SMTP_HOST": "smtp.example.com", "RUALENS_SMTP_TLS": "TLS",
				"RUALENS_SMTP_FROM":     "RuaLens <dmarc@example.com>",
				"RUALENS_SMTP_USERNAME": "user", "RUALENS_SMTP_PASSWORD": "pass",
			},
			want: SMTPConfig{Host: "smtp.example.com", Port: 465, TLS: SMTPTLS, Username: "user", Password: "pass"},
			from: `"RuaLens" <dmarc@example.com>`,
		},
		{
			name: "no tls with port",
			env: map[string]string{
				"RUALENS_SMTP_HOST": "mailpit", "RUALENS_SMTP_TLS": "none", "RUALENS_SMTP_PORT": "1025",
				"RUALENS_SMTP_FROM": "dmarc@example.com",
			},
			want: SMTPConfig{Host: "mailpit", Port: 1025, TLS: SMTPNoTLS},
			from: "<dmarc@example.com>",
		},
		{name: "missing from", env: map[string]string{"RUALENS_SMTP_HOST": "smtp.example.com"}, wantErr: true},
		{
			name:    "bad tls",
			env:     map[string]string{"RUALENS_SMTP_HOST": "smtp.example.com", "RUALENS_SMTP_FROM": "a@example.com", "RUALENS_SMTP_TLS": "ssl"},
			wantErr: true,
		},
		{
			name:    "bad port",
			env:     map[string]string{"RUALENS_SMTP_HOST": "smtp.example.com", "RUALENS_SMTP_FROM": "a@example.com", "RUALENS_SMTP_PORT": "70000"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"HOST", "PORT", "USERNAME", "PASSWORD", "FROM", "TLS"} {
				t.Setenv("RUALENS_SMTP_"+k, "")
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			c, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("Load succeeded")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := c.SMTP
			var from string
			if got.From != nil {
				from = got.From.String()
			}
			got.From = nil
			if got != tt.want || from != tt.from {
				t.Errorf("SMTP = %+v from %q, want %+v from %q", got, from, tt.want, tt.from)
			}
			if got.Enabled() != (tt.want.Host != "") {
				t.Errorf("Enabled = %v", got.Enabled())
			}
		})
	}
}

func TestLoadRetention(t *testing.T) {
	// Unset: every kind of data is kept a year.
	s, err := loadRetention()
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]*int{"aggregate": s.AggregateDays, "forensic": s.ForensicDays, "raw": s.RawDays,
		"stats": s.StatsDays, "audit": s.AuditDays} {
		if v == nil || *v != 365 {
			t.Errorf("default %s days = %v, want 365", name, v)
		}
	}

	t.Setenv("RUALENS_RETENTION_AGGREGATE_DAYS", "730")
	t.Setenv("RUALENS_RETENTION_RAW_DAYS", "0")
	if s, err = loadRetention(); err != nil {
		t.Fatal(err)
	}
	if s.AggregateDays == nil || *s.AggregateDays != 730 || s.RawDays != nil || s.ForensicDays == nil ||
		*s.ForensicDays != 365 || s.AuditDays == nil || *s.AuditDays != 365 {
		t.Errorf("loadRetention = %+v", s)
	}
	t.Setenv("RUALENS_RETENTION_AUDIT_DAYS", "0")
	if s, err := loadRetention(); err != nil || s.AuditDays != nil {
		t.Errorf("RUALENS_RETENTION_AUDIT_DAYS=0: %+v, %v", s, err)
	}
	for _, v := range []string{"10", "forever"} {
		t.Setenv("RUALENS_RETENTION_STATS_DAYS", v)
		if _, err := loadRetention(); err == nil {
			t.Errorf("RUALENS_RETENTION_STATS_DAYS=%s accepted", v)
		}
	}
}

func TestDefaultLocale(t *testing.T) {
	c, err := Load()
	if err != nil || c.DefaultLocale != "en" {
		t.Fatalf("default: %v, %v", c, err)
	}
	t.Setenv("RUALENS_DEFAULT_LOCALE", "EN")
	if c, err := Load(); err != nil || c.DefaultLocale != "en" {
		t.Errorf("EN: %v, %v", c, err)
	}
	t.Setenv("RUALENS_DEFAULT_LOCALE", "xx")
	if _, err := Load(); err == nil {
		t.Error("unsupported locale accepted")
	}
}

func TestAdminEmail(t *testing.T) {
	t.Setenv("RUALENS_ADMIN_EMAIL", " admin@example.com ")
	if c, err := Load(); err != nil || c.AdminEmail != "admin@example.com" {
		t.Errorf("admin email: %v, %v", c, err)
	}
	for _, bad := range []string{"admin", "Admin <admin@example.com>"} {
		t.Setenv("RUALENS_ADMIN_EMAIL", bad)
		if _, err := Load(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
