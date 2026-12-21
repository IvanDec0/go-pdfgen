package barcode

import (
	"reflect"
	"testing"
)

func TestCode128Values(t *testing.T) {
	cases := []struct {
		data string
		want []int
	}{
		{"ABC", []int{104, 33, 34, 35, 1, 106}},
		{"123456", []int{105, 12, 34, 56, 44, 106}},
		{"12345", []int{104, 17, 99, 23, 45, 53, 106}},
		{"A\x01B", []int{104, 33, 101, 65, 34, 52, 106}},
	}
	for _, tc := range cases {
		got, err := encodeCode128Values(tc.data)
		if err != nil {
			t.Fatalf("encodeCode128Values(%q): %v", tc.data, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("encodeCode128Values(%q) = %v, want %v", tc.data, got, tc.want)
		}
	}
}

func TestCode128ModulePatterns(t *testing.T) {
	// Every non-stop pattern is six alternating widths summing to 11 modules;
	// stop is seven widths summing to 13.
	for value := 0; value < len(code128Patterns); value++ {
		count := 6
		sum := 0
		if value == codeStop {
			count = 7
		}
		for i := 0; i < count; i++ {
			if code128Patterns[value][i] <= 0 {
				t.Errorf("pattern %d width %d is not positive", value, i)
			}
			sum += code128Patterns[value][i]
		}
		want := 11
		if value == codeStop {
			want = 13
		}
		if sum != want {
			t.Errorf("pattern %d widths sum to %d, want %d", value, sum, want)
		}
	}

	bits, err := EncodeCode128("ABC")
	if err != nil {
		t.Fatalf("EncodeCode128: %v", err)
	}
	if len(bits) != 5*11+13 {
		t.Errorf("ABC module count = %d, want %d", len(bits), 5*11+13)
	}
	if !bits[0] || !bits[len(bits)-1] {
		t.Error("symbol must start and end with a bar")
	}
	// Start B pattern 211214 begins with bar(2) space(1) bar(1) space(2) bar(1) space(4).
	wantPrefix := []bool{true, true, false, true, false, false, true, false}
	if !reflect.DeepEqual(bits[:len(wantPrefix)], wantPrefix) {
		t.Errorf("ABC prefix = %v, want %v", bits[:len(wantPrefix)], wantPrefix)
	}

	allDigits, err := EncodeCode128("123456")
	if err != nil {
		t.Fatalf("EncodeCode128 digits: %v", err)
	}
	if len(allDigits) != 5*11+13 {
		t.Errorf("123456 module count = %d, want %d", len(allDigits), 5*11+13)
	}
}

func TestCode128Errors(t *testing.T) {
	for _, data := range []string{"", "café", "\x80"} {
		if _, err := EncodeCode128(data); err == nil {
			t.Errorf("EncodeCode128(%q) succeeded, want error", data)
		}
	}
}

func TestCode128LongMixedData(t *testing.T) {
	bits, err := EncodeCode128("Order 12345678-Batch 000123")
	if err != nil {
		t.Fatalf("EncodeCode128: %v", err)
	}
	if len(bits) == 0 || !bits[0] || !bits[len(bits)-1] {
		t.Error("symbol should start and end with a bar")
	}
	hasBar, hasSpace := false, false
	for _, bar := range bits {
		if bar {
			hasBar = true
		} else {
			hasSpace = true
		}
	}
	if !hasBar || !hasSpace {
		t.Error("encoded symbol must contain bars and spaces")
	}
}
