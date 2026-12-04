package ports

import (
	"slices"
	"testing"
)

func TestParseValid(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want []int
	}{
		{
			name: "single port",
			spec: "80",
			want: []int{80},
		},
		{
			name: "boundary min port",
			spec: "1",
			want: []int{1},
		},
		{
			name: "boundary max port",
			spec: "65535",
			want: []int{65535},
		},
		{
			name: "multiple ports unsorted and duplicated",
			spec: "443,22,80,22,443",
			want: []int{22, 80, 443},
		},
		{
			name: "port range",
			spec: "20-23",
			want: []int{20, 21, 22, 23},
		},
		{
			name: "single port range where start equals end",
			spec: "8080-8080",
			want: []int{8080},
		},
		{
			name: "mixed specification with overlapping range and whitespace",
			spec: " 443, 22, 80, 79-82, 22 ",
			want: []int{22, 79, 80, 81, 82, 443},
		},
		{
			name: "upper boundary range",
			spec: "65533-65535",
			want: []int{65533, 65534, 65535},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.spec)
			if err != nil {
				t.Fatalf("Parse(%q) returned unexpected error: %v", tc.spec, err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Parse(%q) = %v, want %v", tc.spec, got, tc.want)
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{name: "empty string", spec: ""},
		{name: "whitespace only", spec: "   \t  "},
		{name: "trailing comma", spec: "80,"},
		{name: "leading comma", spec: ",80"},
		{name: "double comma", spec: "80,,443"},
		{name: "port zero", spec: "0"},
		{name: "port above max", spec: "65536"},
		{name: "negative port", spec: "-80"},
		{name: "non-numeric port", spec: "http"},
		{name: "range start exceeds end", spec: "8100-8000"},
		{name: "range missing start", spec: "-100"},
		{name: "range missing end", spec: "100-"},
		{name: "range with multiple hyphens", spec: "1-2-3"},
		{name: "range includes zero", spec: "0-10"},
		{name: "range exceeds max", spec: "65530-65536"},
		{name: "range with non-numeric bound", spec: "80-abc"},
		{name: "valid prefix with invalid suffix", spec: "22,80,70000"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.spec)
			if err == nil {
				t.Fatalf("Parse(%q) succeeded with %v, expected error", tc.spec, got)
			}
		})
	}
}
