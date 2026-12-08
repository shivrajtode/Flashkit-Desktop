// SPDX-License-Identifier: Unlicense OR MIT

// Unit test for the D3D11 driver fallback order (FlashKit Patch 3).
// No build constraints: the function under test is platform-free.

package app

import (
	"reflect"
	"testing"
)

func TestD3D11DriverTypesForEnv(t *testing.T) {
	cases := []struct {
		env  string
		want []uint32
	}{
		{"", []uint32{1, 5}},          // default: hardware, then WARP
		{"hardware", []uint32{1, 5}},  // unknown value: same as default
		{"warp", []uint32{5, 1}},      // warp first, then hardware
		{"WARP", []uint32{5, 1}},      // case-insensitive
		{" warp ", []uint32{5, 1}},    // surrounding space tolerated
	}
	for _, tc := range cases {
		if got := d3d11DriverTypesForEnv(tc.env); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("d3d11DriverTypesForEnv(%q) = %v, want %v", tc.env, got, tc.want)
		}
	}
}
