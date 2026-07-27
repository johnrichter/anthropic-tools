package rostercurrency

import "testing"

func TestNormalizeID(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"claude-sonnet-5", "claude-sonnet-5"},
		{"claude-sonnet-5[1m]", "claude-sonnet-5"},
		{"claude-haiku-4-5-20251001", "claude-haiku-4-5"},
		{"claude-haiku-4-5-20251001[1m]", "claude-haiku-4-5"},
		{"claude-opus-4-8", "claude-opus-4-8"},
		// A bare 8-digit suffix that is not preceded by a hyphen must not be
		// treated as a snapshot date -- it must stay attached to the id.
		{"claude-sonnet-520251001", "claude-sonnet-520251001"},
	}
	for _, c := range cases {
		if got := normalizeID(c.in); got != c.want {
			t.Errorf("normalizeID(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSnapshotDate(t *testing.T) {
	cases := []struct {
		in       string
		wantDate string
		wantOK   bool
	}{
		{"claude-haiku-4-5-20251001", "2025-10-01", true},
		{"claude-haiku-4-5-20251001[1m]", "2025-10-01", true},
		{"claude-sonnet-5", "", false},
		{"claude-sonnet-5-1", "", false},
	}
	for _, c := range cases {
		date, ok := snapshotDate(c.in)
		if ok != c.wantOK || date != c.wantDate {
			t.Errorf("snapshotDate(%q) = (%q, %v), want (%q, %v)", c.in, date, ok, c.wantDate, c.wantOK)
		}
	}
}

func TestParseID(t *testing.T) {
	cases := []struct {
		in         string
		family     string
		generation []int
		ok         bool
	}{
		{"claude-sonnet-5", "sonnet", []int{5}, true},
		{"claude-sonnet-4-6", "sonnet", []int{4, 6}, true},
		{"claude-opus-4-8", "opus", []int{4, 8}, true},
		{"claude-fable-5", "fable", []int{5}, true},
		{"not-a-claude-id", "", nil, false},
		{"claude-sonnet", "", nil, false},   // no generation segment at all
		{"claude-Sonnet-5", "", nil, false}, // uppercase family rejected by the pinned pattern
	}
	for _, c := range cases {
		family, generation, ok := parseID(c.in)
		if ok != c.ok {
			t.Errorf("parseID(%q) ok = %v, want %v", c.in, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if family != c.family {
			t.Errorf("parseID(%q) family = %q, want %q", c.in, family, c.family)
		}
		if len(generation) != len(c.generation) {
			t.Errorf("parseID(%q) generation = %v, want %v", c.in, generation, c.generation)
			continue
		}
		for i := range generation {
			if generation[i] != c.generation[i] {
				t.Errorf("parseID(%q) generation = %v, want %v", c.in, generation, c.generation)
				break
			}
		}
	}
}
