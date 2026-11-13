package providers

import (
	"strings"
	"testing"
)

func TestCatalog(t *testing.T) {
	for _, p := range All() {
		t.Run(p.Key, func(t *testing.T) {
			if p.Key != strings.ToLower(p.Key) || strings.ContainsAny(p.Key, " _.") {
				t.Errorf("key %q is not lowercase with dashes", p.Key)
			}
			if !strings.HasPrefix(p.Website, "https://") || p.DKIMGuide != "" && !strings.HasPrefix(p.DKIMGuide, "https://") {
				t.Errorf("links must use https: %q %q", p.Website, p.DKIMGuide)
			}
			if len(p.PTR) == 0 && len(p.ASN) == 0 {
				t.Error("no ptr or asn to match servers by")
			}
			for _, d := range p.PTR {
				if d != strings.ToLower(d) || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
					t.Errorf("ptr %q must be a lowercase domain without dots at the ends", d)
				}
				if got := Match("mail-1.out."+d, 0); got != p.Key {
					t.Errorf("Match(subdomain of %s) = %q", d, got)
				}
				if got := Match(strings.ToUpper(d)+".", 0); got != p.Key {
					t.Errorf("Match(%s, uppercase with root dot) = %q", d, got)
				}
			}
			for _, a := range p.ASN {
				if got := Match("", a); got != p.Key {
					t.Errorf("Match(AS%d) = %q", a, got)
				}
			}
			for _, d := range p.DKIM {
				if got := MatchDKIM("s1." + d); got != p.Key {
					t.Errorf("MatchDKIM(subdomain of %s) = %q", d, got)
				}
			}
			if Get(p.Key) == nil {
				t.Error("Get by key")
			}
		})
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		ptr  string
		asn  int64
		want string
	}{
		{"mail-sor-f41.google.com", 0, "google"},
		{"mail-db8eur05on2050.outbound.protection.outlook.com", 8075, "microsoft"},
		{"a8-30.smtp-out.amazonses.com", 16509, "amazon-ses"},
		{"o1.ptr1234.example.com", 11377, "sendgrid"},
		// Reverse DNS wins over the network.
		{"mail.mtasv.net", 15169, "postmark"},
		// Label boundaries: notgoogle.com is not google.com.
		{"mx.notgoogle.com", 0, ""},
		// Shared networks are not providers.
		{"ec2-192-0-2-1.compute.amazonaws.com", 16509, ""},
		{"", 0, ""},
	}
	for _, tt := range tests {
		if got := Match(tt.ptr, tt.asn); got != tt.want {
			t.Errorf("Match(%q, %d) = %q, want %q", tt.ptr, tt.asn, got, tt.want)
		}
	}
	if MatchDKIM("example.com") != "" || MatchDKIM("example-com.20230601.gappssmtp.com") != "google" {
		t.Error("MatchDKIM")
	}
	if Version == "" || Get("missing") != nil {
		t.Error("Version or Get")
	}
}
