package dmarc

import (
	"reflect"
	"testing"
)

func TestParseAuthResults(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     []AuthResult
	}{
		{
			name: "full header",
			in: `mx.google.com; dkim=pass header.i=@Mail.Example.org header.s=s1 header.b=abc;
				spf=fail (google.com: domain of bounce@bad.example does not designate 192.0.2.1 as permitted sender) smtp.mailfrom=bounce@Bad.Example;
				dmarc=fail (p=REJECT sp=REJECT dis=REJECT) header.from=example.com`,
			want: []AuthResult{
				{Method: "dkim", Result: "pass", Domain: "mail.example.org", Selector: "s1"},
				{Method: "spf", Result: "fail", Domain: "bad.example"},
			},
		},
		{
			name: "header.d wins over header.i, nested comments",
			in:   `example.net; DKIM=Fail (bad (really) signature; v=1) header.d=example.com. header.i=@other.example; spf=none smtp.helo=mx.example.net`,
			want: []AuthResult{
				{Method: "dkim", Result: "fail", Domain: "example.com"},
				{Method: "spf", Result: "none", Domain: "mx.example.net"},
			},
		},
		{
			name: "unsigned mail and an empty MAIL FROM",
			in:   `dkim=none (message not signed) header.d=none; spf=softfail smtp.mailfrom="" smtp.helo=relay.example`,
			want: []AuthResult{
				{Method: "dkim", Result: "none", Domain: "none"},
				{Method: "spf", Result: "softfail", Domain: "relay.example"},
			},
		},
		{name: "nothing to read", in: `mx.example.com; none`},
		{name: "empty", in: ``},
	} {
		if got := ParseAuthResults(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
