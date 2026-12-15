package ui

import "testing"

func TestFormatBytesPrecision(t *testing.T) {
	cases := []struct {
		name string
		in   int64
		want string
	}{
		{"zero", 0, "0 B"},
		{"sub-KB", 999, "999 B"},
		{"1 KB", 1024, "1.0 KB"},
		{"600 KB", 614400, "600.0 KB"},
		{"1.4 MB", 1468006, "1.4 MB"},
		{"1 GB", 1 << 30, "1.0 GB"},
		{"2.4 GB", 2576980378, "2.4 GB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatBytes(tc.in)
			if got != tc.want {
				t.Errorf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
