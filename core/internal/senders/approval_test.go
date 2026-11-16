package senders

import (
	"net/netip"
	"testing"

	"github.com/google/uuid"
)

func TestApprovalCovers(t *testing.T) {
	dom, other := uuid.New(), uuid.New()
	ip := netip.MustParseAddr("192.0.2.10")
	rng := netip.MustParsePrefix("192.0.2.0/28")
	for _, tc := range []struct {
		name string
		a    Approval
		src  Source
		want bool
	}{
		{"provider", Approval{Provider: "sendgrid"}, Source{dom, "sendgrid", ip, "o1.sendgrid.net"}, true},
		{"other provider", Approval{Provider: "sendgrid"}, Source{dom, "mailgun", ip, ""}, false},
		{"range", Approval{IPRange: &rng}, Source{dom, "", ip, ""}, true},
		{"mapped address in range", Approval{IPRange: &rng}, Source{dom, "", netip.MustParseAddr("::ffff:192.0.2.10"), ""}, true},
		{"ptr domain itself", Approval{PTRDomain: "aruba.it"}, Source{dom, "", ip, "aruba.it"}, true},
		{"ptr subdomain", Approval{PTRDomain: "aruba.it"}, Source{dom, "", ip, "smtp-out.mail.aruba.it"}, true},
		{"ptr case and trailing dot", Approval{PTRDomain: "aruba.it"}, Source{dom, "", ip, "SMTP.Aruba.IT."}, true},
		{"ptr suffix of another label", Approval{PTRDomain: "aruba.it"}, Source{dom, "", ip, "notaruba.it"}, false},
		{"ptr parent domain", Approval{PTRDomain: "mail.aruba.it"}, Source{dom, "", ip, "smtp.aruba.it"}, false},
		{"no reverse dns", Approval{PTRDomain: "aruba.it"}, Source{dom, "", ip, ""}, false},
		{"for this domain", Approval{PTRDomain: "aruba.it", DomainID: &dom}, Source{dom, "", ip, "smtp.aruba.it"}, true},
		{"for another domain", Approval{PTRDomain: "aruba.it", DomainID: &other}, Source{dom, "", ip, "smtp.aruba.it"}, false},
	} {
		if got := tc.a.covers(tc.src); got != tc.want {
			t.Errorf("%s: covers = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestKindOf(t *testing.T) {
	rng := netip.MustParsePrefix("192.0.2.0/28")
	for a, want := range map[*Approval]string{
		{Provider: "sendgrid"}:  ApprovalProvider,
		{IPRange: &rng}:         ApprovalIPRange,
		{PTRDomain: "aruba.it"}: ApprovalPTRDomain,
	} {
		if got := KindOf(*a); got != want {
			t.Errorf("KindOf(%+v) = %q, want %q", *a, got, want)
		}
	}
}

func TestKey(t *testing.T) {
	asn := int64(64500)
	ip := netip.MustParseAddr("203.0.113.1")
	for _, c := range []struct {
		provider, ptr string
		asn           *int64
		want          string
	}{
		{"sendgrid", "o1.mail.sendgrid.net", &asn, "sendgrid"},
		{"", "mx1.mail.example.co.uk", &asn, "example.co.uk"},
		{"", "", &asn, "AS64500"},
		{"", "", nil, "203.0.113.1"},
	} {
		if got := Key(c.provider, ip, c.ptr, c.asn); got != c.want {
			t.Errorf("Key(%q, %q) = %q, want %q", c.provider, c.ptr, got, c.want)
		}
	}
}
