package money

import "testing"

func TestConvert(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		amount    int64
		fromExp   int
		toExp     int
		rate      string
		want      int64
		expectErr bool
	}{
		{"usd cents to cny fen", 999, 2, 2, "7.18", 7173, false},
		{"same currency", 6800, 2, 2, "1", 6800, false},
		{"jpy to cny", 1500, 0, 2, "0.048", 7200, false},
		{"kwd to usd cents", 1250, 3, 2, "3.26", 408, false},
		{"round half up", 5, 2, 2, "0.5", 3, false},
		{"zero rate", 100, 2, 2, "0", 0, true},
		{"negative rate", 100, 2, 2, "-1", 0, true},
		{"bad rate", 100, 2, 2, "abc", 0, true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Convert(tc.amount, tc.fromExp, tc.toExp, tc.rate)
			if tc.expectErr {
				if err == nil {
					t.Fatalf("expected error, got %d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestFormatMinor(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		amount int64
		exp    int
		want   string
	}{
		"cny": {6800, 2, "68.00"},
		"jpy": {1500, 0, "1500"},
		"kwd": {1250, 3, "1.250"},
		"neg": {-1250, 3, "-1.250"},
	}
	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := FormatMinor(tc.amount, tc.exp); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
