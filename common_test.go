package kurohelper

import "testing"

func TestTruncateRunes(t *testing.T) {
	for _, tc := range []struct {
		input string
		limit int
		want  string
	}{
		{"", 3, ""},
		{"abc", 0, ""},
		{"abc", 1, "…"},
		{"遊戲🎮", 4, "遊戲🎮"},
		{"遊戲🎮", 3, "遊戲🎮"},
		{"遊戲🎮A", 3, "遊戲…"},
		{"🎮遊戲", 2, "🎮…"},
	} {
		if got := TruncateRunes(tc.input, tc.limit); got != tc.want {
			t.Errorf("TruncateRunes(%q, %d) = %q, want %q", tc.input, tc.limit, got, tc.want)
		}
	}
}
