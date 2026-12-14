package plugin

import (
	"errors"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// TestVerifyPinEdit pins the read-back check: the result must equal the
// original with only the id's enable element and methods key changed,
// across the whole document ([plugins.options] included).
func TestVerifyPinEdit(t *testing.T) {
	t.Parallel()
	const orig = "[plugins]\nenable = [\"go\", \"jq\"]\n\n[plugins.options.go]\nx = \"1\"\n\n[container]\nimage = \"u\"\n"
	cases := []struct {
		name, out, method string
		wantErr           bool
	}{
		{name: "only_pin_changed", out: "[plugins]\nenable = [\"go=1.23.4\", \"jq\"]\n\n[plugins.options.go]\nx = \"1\"\n\n[container]\nimage = \"u\"\n"},
		{
			name: "pin_and_method", method: "binary",
			out: "[plugins]\nenable = [\"go=1.23.4\", \"jq\"]\n\n[plugins.methods]\ngo = \"binary\"\n\n[plugins.options.go]\nx = \"1\"\n\n[container]\nimage = \"u\"\n",
		},
		{name: "options_changed", wantErr: true, out: "[plugins]\nenable = [\"go=1.23.4\", \"jq\"]\n\n[plugins.options.go]\nx = \"2\"\n\n[container]\nimage = \"u\"\n"},
		{name: "other_element_changed", wantErr: true, out: "[plugins]\nenable = [\"go=1.23.4\"]\n\n[plugins.options.go]\nx = \"1\"\n\n[container]\nimage = \"u\"\n"},
		{name: "outside_plugins_changed", wantErr: true, out: "[plugins]\nenable = [\"go=1.23.4\", \"jq\"]\n\n[plugins.options.go]\nx = \"1\"\n\n[container]\nimage = \"v\"\n"},
		{name: "method_missing", method: "binary", wantErr: true, out: "[plugins]\nenable = [\"go=1.23.4\", \"jq\"]\n\n[plugins.options.go]\nx = \"1\"\n\n[container]\nimage = \"u\"\n"},
		{name: "not_toml", wantErr: true, out: "[plugins]\nenable = [\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var before map[string]any
			if err := toml.Unmarshal([]byte(orig), &before); err != nil {
				t.Fatalf("decode orig: %v", err)
			}
			err := verifyPinEdit(before, []byte(tc.out), "go", "go=1.23.4", tc.method)
			if tc.wantErr != errors.Is(err, ErrPinWriteVerify) {
				t.Errorf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
