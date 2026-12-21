package config

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseByteSize pins that parseByteSize reads a size as Compose v5.8.1
// (compose-go v2.17.0) does: the bytes it gives, or that it refuses.
func TestParseByteSize(t *testing.T) {
	t.Parallel()
	const refused = math.MinInt64
	cases := []struct {
		in   string
		want int64
	}{
		{"1gb", 1073741824},
		{"1GB", 1073741824},
		{"1g", 1073741824},
		{"1G", 1073741824},
		{"1Gb", 1073741824},
		{"1gib", 1073741824},
		{"1GiB", 1073741824},
		{"1 gb", 1073741824},
		{"1.5g", 1610612736},
		{".5g", 536870912},
		{"1.g", 1073741824},
		{"1e3", 1000},
		{"1e3k", 1024000},
		{"1E-1k", 102},
		{"+1024", 1024},
		{"-1", -1},
		{"0", 0},
		{"0g", 0},
		{"0.0001k", 0},
		{"1024", 1024},
		{"1b", 1},
		{"1kb", 1024},
		{"1tb", 1099511627776},
		{"1pb", 1125899906842624},
		{"1 ", 1},
		{"1.0", 1},
		{"1.0b", 1},
		{"10.0e-1", 1},
		{"9223372036854775807", 9223372036854775807},
		{"8388607t", 9223370937343148032},
		{"1  gb", refused},
		{"+1g", refused},
		{"-1g", refused},
		{"0.5", refused},
		{"1.5b", refused},
		{"1eb", refused},
		{"1gbb", refused},
		{"  1g", refused},
		{"1g ", refused},
		{"1_000", refused},
		{"0x10", refused},
		{"abc", refused},
		{"", refused},
		{"9223372036854775808", refused},
		{"8589934592g", refused},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			got, ok := parseByteSize(tc.in)
			if tc.want == refused {
				require.False(t, ok, "got %d", got)
				return
			}
			require.True(t, ok)
			require.Equal(t, tc.want, got)
		})
	}
}
