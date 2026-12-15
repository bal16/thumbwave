package main

import "testing"

func TestValidateMaxSlots(t *testing.T) {
	for _, tc := range []struct {
		n     int
		valid bool
	}{
		{-1, false},
		{0, false},
		{1, true},
		{2, true},
		{4, true},
		{5, false},
	} {
		err := validateMaxSlots(tc.n)
		if tc.valid && err != nil {
			t.Fatalf("validateMaxSlots(%d) = %v, want nil", tc.n, err)
		}
		if !tc.valid && err == nil {
			t.Fatalf("validateMaxSlots(%d) = nil, want error", tc.n)
		}
	}
}
