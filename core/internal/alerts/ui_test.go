package alerts

import (
	"os"
	"strings"
	"testing"
)

// TestUIAlertGroups checks that the UI puts every alert type in a section of
// the rules page, in alertGroups of ui/src/lib/alerts.ts.
func TestUIAlertGroups(t *testing.T) {
	src, err := os.ReadFile("../../../ui/src/lib/alerts.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(src), "const alertGroups: Record<string, AlertGroup> = {")
	if !ok {
		t.Fatal("alertGroups not found in ui/src/lib/alerts.ts")
	}
	groups, _, _ := strings.Cut(rest, "\n}")
	for _, ev := range Builtin().evaluators {
		if !strings.Contains(groups, "\n  "+ev.Type()+": '") {
			t.Errorf("alert type %s has no group in alertGroups of ui/src/lib/alerts.ts", ev.Type())
		}
	}
}
