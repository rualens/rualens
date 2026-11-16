package api

import (
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestParseFiltersDomains(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		query string
		want  []uuid.UUID
	}{
		{"", nil},
		{"?domain_id=", nil},
		{"?domain_id=" + a.String(), []uuid.UUID{a}},
		{"?domain_id=" + a.String() + "&domain_id=" + b.String(), []uuid.UUID{a, b}},
		{"?domain_id=" + a.String() + "," + b.String() + "&domain_id=" + c.String(), []uuid.UUID{a, b, c}},
	} {
		f, err := parseFilters(httptest.NewRequest("GET", "/x"+tc.query, nil))
		if err != nil {
			t.Fatalf("%q: %v", tc.query, err)
		}
		if len(f.DomainIDs) != len(tc.want) {
			t.Fatalf("%q: domains = %v, want %v", tc.query, f.DomainIDs, tc.want)
		}
		for i := range tc.want {
			if f.DomainIDs[i] != tc.want[i] {
				t.Errorf("%q: domains = %v, want %v", tc.query, f.DomainIDs, tc.want)
			}
		}
	}
	if _, err := parseFilters(httptest.NewRequest("GET", "/x?domain_id="+a.String()+",nope", nil)); err == nil {
		t.Error("invalid domain_id accepted")
	}
}
