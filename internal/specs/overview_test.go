package specs

import "testing"

func TestParseConfirmedIDs_RealFixture(t *testing.T) {
	root := mustParseFixture(t, "testdata/overview.html")
	ids := parseConfirmedIDs(root)
	if len(ids) == 0 {
		t.Fatal("no confirmed API IDs parsed from real overview fixture")
	}
	for name, id := range ids {
		if id == "" {
			t.Errorf("model %q resolved to an empty confirmed id", name)
		}
	}
}

func TestResolveModelID_FallsBackToSlugWhenUnconfirmed(t *testing.T) {
	confirmed := map[string]string{"Claude Opus 4.8": "claude-opus-4-8-20260601"}

	id, ok := resolveModelID("Claude Opus 4.8", confirmed)
	if !ok || id != "claude-opus-4-8-20260601" {
		t.Errorf("known model: got (%q, %v)", id, ok)
	}

	id, ok = resolveModelID("Claude Opus 4 (retired)", confirmed)
	if ok {
		t.Error("retired model absent from overview must not be reported as confirmed")
	}
	if id != "claude-opus-4" {
		t.Errorf("unconfirmed model should still get a deterministic slug, got %q", id)
	}
}
