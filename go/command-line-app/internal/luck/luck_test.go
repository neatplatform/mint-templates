package luck

import "testing"

func TestBetween(t *testing.T) {
	tests := []struct {
		name          string
		min, max      int
		expectedError bool
	}{
		{"Dice", 1, 6, false},
		{"Negative", -10, -1, false},
		{"AcrossZero", -5, 5, false},
		{"MinGreaterThanMax", 6, 1, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n, err := Between(tc.min, tc.max)

			if tc.expectedError {
				if err == nil {
					t.Fatalf("expected an error, got %d", n)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if n < tc.min || n > tc.max {
				t.Errorf("Between(%d, %d) = %d; out of range", tc.min, tc.max, n)
			}
		})
	}
}
