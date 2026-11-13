package dnscheck

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// policyServer serves MTA-STS policies by host over TLS, and returns a
// client that reaches it for any host and does not follow redirects.
func policyServer(t *testing.T, policies map[string]func(w http.ResponseWriter)) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := policies[r.Host]
		if !ok || r.URL.Path != "/.well-known/mta-sts.txt" {
			http.NotFound(w, r)
			return
		}
		h(w)
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	// The test certificate covers example.com; the Host header keeps the policy host.
	tr.TLSClientConfig.ServerName = "example.com"
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func policy(ctype, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", ctype)
		w.Write([]byte(body))
	}
}

func TestCheckMTASTS(t *testing.T) {
	ctx := context.Background()
	good := "version: STSv1\r\nmode: enforce\r\nmx: mx1.example.com\r\nmx: *.mail.example.com\r\nmax_age: 604800\r\n"
	client := policyServer(t, map[string]func(http.ResponseWriter){
		"mta-sts.good.example":     policy("text/plain; charset=utf-8", strings.ReplaceAll(good, "example.com", "good.example")),
		"mta-sts.testing.example":  policy("text/plain", "version: STSv1\nmode: testing\nmx: other.example\nmax_age: 3600\n"),
		"mta-sts.html.example":     policy("text/html", strings.ReplaceAll(good, "example.com", "html.example")),
		"mta-sts.broken.example":   policy("text/plain", "mode: sometimes\n"),
		"mta-sts.redirect.example": func(w http.ResponseWriter) { w.Header().Set("Location", "https://x/"); w.WriteHeader(http.StatusFound) },
	})
	r := fakeResolver{
		"_mta-sts.good.example":     {"v=STSv1; id=20261113T01"},
		"mx:good.example":           {"mx1.good.example.", "a.mail.good.example"},
		"_smtp._tls.good.example":   {"v=TLSRPTv1; rua=mailto:tls@good.example,https://tls.example/report"},
		"_mta-sts.testing.example":  {"v=STSv1; id=1"},
		"mx:testing.example":        {"mx.testing.example"},
		"_mta-sts.html.example":     {"v=STSv1; id=1"},
		"mx:html.example":           {"mx1.html.example", "b.a.mail.html.example"},
		"_smtp._tls.html.example":   {"v=TLSRPTv1; rua=ftp://x"},
		"_mta-sts.broken.example":   {"v=STSv1; id=not-valid!"},
		"_mta-sts.redirect.example": {"v=STSv1; id=1"},
		"_mta-sts.missing.example":  {"v=STSv1; id=1"},
		"_mta-sts.two.example":      {"v=STSv1; id=1", "v=STSv1; id=2"},
	}
	tests := []struct {
		domain string
		want   []string // "severity:substring"
	}{
		{"good.example", nil},
		{"none.example", []string{"info:No MTA-STS record"}},
		{"two.example", []string{"error:Multiple MTA-STS records", "warning:No TLS-RPT record"}},
		{"testing.example", []string{"warning:Mode testing", "warning:max_age under a day",
			"warning:mx.testing.example is not listed", "warning:No TLS-RPT record"}},
		{"html.example", []string{"warning:text/html", "error:b.a.mail.html.example is not listed",
			"error:must be a mailto: or https: URI"}},
		{"broken.example", []string{"error:invalid id=", "error:version: STSv1", "error:invalid mode",
			"error:invalid max_age", "error:no mx hosts", "warning:No TLS-RPT record"}},
		{"redirect.example", []string{"error:HTTP 302; senders do not follow redirects", "warning:No TLS-RPT record"}},
		{"missing.example", []string{"error:HTTP 404", "warning:No TLS-RPT record"}},
	}
	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			m := CheckMTASTS(ctx, r, client, tt.domain)
			var got []string
			for _, f := range m.Findings {
				got = append(got, string(f.Severity)+":"+f.Message)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("findings:\n%s\nwant %v", strings.Join(got, "\n"), tt.want)
			}
			for i, w := range tt.want {
				sev, sub, _ := strings.Cut(w, ":")
				if !strings.HasPrefix(got[i], sev+":") || !strings.Contains(got[i], sub) {
					t.Errorf("finding %d = %q, want %s", i, got[i], w)
				}
			}
		})
	}

	m := CheckMTASTS(ctx, r, client, "good.example")
	if m.ID != "20261113t01" || m.Policy == nil || m.Policy.Mode != "enforce" || m.Policy.MaxAge != 604800 ||
		len(m.Policy.MX) != 2 || len(m.TLSRPT.RUA) != 2 || m.PolicyURL != "https://mta-sts.good.example/.well-known/mta-sts.txt" {
		t.Errorf("good = %+v", m)
	}
}

func TestSTSMXMatch(t *testing.T) {
	p := []string{"mx.example.com", "*.mail.example.com"}
	for host, want := range map[string]bool{
		"mx.example.com": true, "a.mail.example.com": true, "mail.example.com": false,
		"a.b.mail.example.com": false, "mx2.example.com": false,
	} {
		if got := stsMXMatch(p, host); got != want {
			t.Errorf("stsMXMatch(%s) = %v, want %v", host, got, want)
		}
	}
}
