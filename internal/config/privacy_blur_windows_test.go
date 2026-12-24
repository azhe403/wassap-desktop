package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeWindows(t *testing.T) {
	type w = PrivacyBlurWindow
	cases := []struct {
		name string
		in   []w
		want []w
	}{
		{"sorts by start", []w{{"13:00", "16:00"}, {"08:00", "11:00"}, {"11:30", "12:00"}}, []w{{"08:00", "11:00"}, {"11:30", "12:00"}, {"13:00", "16:00"}}},
		{"touching is allowed", []w{{"11:00", "13:00"}, {"08:00", "11:00"}}, []w{{"08:00", "11:00"}, {"11:00", "13:00"}}},
		{"overlap dropped", []w{{"08:00", "11:00"}, {"10:59", "12:00"}}, []w{{"08:00", "11:00"}}},
		{"contained dropped", []w{{"08:00", "16:00"}, {"10:00", "11:00"}}, []w{{"08:00", "16:00"}}},
		{"duplicate dropped", []w{{"08:00", "11:00"}, {"08:00", "11:00"}}, []w{{"08:00", "11:00"}}},
		{"overnight tail overlaps morning", []w{{"22:00", "06:00"}, {"05:00", "07:00"}}, []w{{"05:00", "07:00"}}},
		{"overnight touching morning", []w{{"22:00", "06:00"}, {"06:00", "07:00"}}, []w{{"06:00", "07:00"}, {"22:00", "06:00"}}},
		{"24h blocks everything", []w{{"00:00", "00:00"}, {"08:00", "09:00"}}, []w{{"00:00", "00:00"}}},
		{"invalid dropped", []w{{"bad", "11:00"}, {"13:00", "16:00"}}, []w{{"13:00", "16:00"}}},
		{"empty falls back", nil, []w{{"09:00", "17:00"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeWindows(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

// A config written before multiple windows existed keeps its times, and the
// old keys disappear on the next write.
func TestLegacyScheduleMigrates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	legacy := `{"privacyBlur":{"enabled":false,"schedule":{"enabled":true,"on":"08:15","off":"16:45","days":[1,2]}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(path).MergePrivacyBlurSettings(map[string]any{"enabled": true})
	if err != nil {
		t.Fatal(err)
	}
	want := PrivacyBlurSchedule{Enabled: true, Windows: []PrivacyBlurWindow{{"08:15", "16:45"}}, Days: []int{1, 2}}
	if !reflect.DeepEqual(got.Schedule, want) {
		t.Fatalf("got %+v want %+v", got.Schedule, want)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), `"on"`); n != 1 {
		t.Fatalf("legacy key still written (%d \"on\" keys):\n%s", n, raw)
	}
}
