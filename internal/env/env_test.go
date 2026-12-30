package env

import (
	"testing"
)

func TestGet(t *testing.T) {
	tests := []struct {
		name string
		key  string
		env  string
		def  string
		want string
	}{
		{
			name: "environment variable set",
			key:  "WAAS_TEST_VALUE",
			env:  "configured",
			def:  "default",
			want: "configured",
		},
		{
			name: "environment variable unset",
			key:  "WAAS_TEST_UNSET",
			def:  "default",
			want: "default",
		},
		{
			name: "environment variable empty",
			key:  "WAAS_TEST_EMPTY",
			env:  "",
			def:  "default",
			want: "default",
		},
		{
			name: "empty default",
			key:  "WAAS_TEST_UNSET_DEFAULT",
			def:  "",
			want: "",
		},
		{
			name: "both empty",
			key:  "WAAS_TEST_BOTH_EMPTY",
			env:  "",
			def:  "",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.key, tt.env)

			got := Get(tt.key, tt.def)
			if got != tt.want {
				t.Fatalf("Get(%q, %q) = %q, want %q", tt.key, tt.def, got, tt.want)
			}
		})
	}
}
