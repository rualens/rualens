package apimsg

import (
	"fmt"
	"testing"
)

func TestError(t *testing.T) {
	e := New("field_required", "{field} is required in {kind}", "field", "API key", "kind", "Gandi")
	if e.Error() != "API key is required in Gandi" || e.Key != "field_required" || e.Params["field"] != "API key" {
		t.Errorf("error = %q %+v", e.Error(), e)
	}
	if got := From(fmt.Errorf("wrapped: %w", e)); got != e {
		t.Errorf("From = %v", got)
	}
	if From(fmt.Errorf("plain")) != nil {
		t.Error("From found an Error in a plain error")
	}
	if New("k", "plain").Params != nil {
		t.Error("params without any")
	}
}
