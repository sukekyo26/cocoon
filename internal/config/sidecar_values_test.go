package config_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
)

// TestValidate_SidecarValueTypes pins which shapes [services.<name>] ports,
// command and healthcheck accept, and where a rejection is located. Each
// rejected value used to reach docker-compose.yml as a %v string.
func TestValidate_SidecarValueTypes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		line     string
		wantLoc  string // "" = accepted
		wantCode string
	}{
		// ports: same rule as [ports].forward.
		{"ports short forms", `ports = ["3000", "3000-3005", "8000:8000", "9090-9091:8080-8081", "127.0.0.1:8001:8001", "127.0.0.1:5000-5010:5000-5010", "6060:6060/udp", "[::1]:80:80"]`, "", ""},
		{"ports long form", `ports = [{ target = 80, published = 8080 }]`, "", ""},
		{"ports long form host_ip only", `ports = [{ target = 6379, host_ip = "127.0.0.1" }]`, "", ""},
		{"ports long form published range", `ports = [{ target = 80, published = "8000-8010", protocol = "udp" }]`, "", ""},
		{"ports bad short form", `ports = ["abc"]`, "services.db.ports.0", "err_portfld_short_form_nomatch"},
		{"ports empty host port", `ports = ["127.0.0.1::6379"]`, "services.db.ports.0", "err_portfld_short_form_nomatch"},
		{"ports out of range", `ports = ["70000"]`, "services.db.ports.0", "err_portfld_short_form_range"},
		{"ports int", `ports = [6379]`, "services.db.ports.0", "err_portfld_int_form_removed"},
		{"ports bool", `ports = [true]`, "services.db.ports.0", "err_portfld_must_be_string_or_table"},
		{"ports date", `ports = [2024-01-02]`, "services.db.ports.0", "err_portfld_must_be_string_or_table"},
		{"ports nested array", `ports = [["80"]]`, "services.db.ports.0", "err_portfld_must_be_string_or_table"},
		{"ports unknown key", `ports = [{ target = 80, foo = 1 }]`, "services.db.ports.0", "err_portfld_unknown_key"},
		{"ports string target", `ports = [{ target = "80" }]`, "services.db.ports.0.target", "err_portfld_must_be_integer"},
		{"ports second entry", `ports = ["80", { target = 0 }]`, "services.db.ports.1.target", "err_portfld_must_be_in_range"},

		// command: a string or an array of strings.
		{"command string", `command = "redis-server --appendonly yes"`, "", ""},
		{"command empty string", `command = ""`, "", ""},
		{"command array", `command = ["redis-server", "--appendonly", "yes"]`, "", ""},
		{"command empty array", `command = []`, "", ""},
		{"command array with empty item", `command = ["a", ""]`, "", ""},
		{"command int", `command = 5`, "services.db.command", "err_field_command_type"},
		{"command float", `command = 1.5`, "services.db.command", "err_field_command_type"},
		{"command bool", `command = true`, "services.db.command", "err_field_command_type"},
		{"command date", `command = 2024-01-02`, "services.db.command", "err_field_command_type"},
		{"command table", `command = { a = "b" }`, "services.db.command", "err_field_command_type"},
		{"command array with int", `command = ["sleep", 10]`, "services.db.command.1", "err_field_command_item_type"},
		{"command nested array", `command = [["a"]]`, "services.db.command.0", "err_field_command_item_type"},

		// healthcheck: any TOML value but a date or time, at any depth.
		{"healthcheck scalars and array", `healthcheck = { test = ["CMD", "redis-cli", "ping"], interval = "5s", retries = 3, disable = false }`, "", ""},
		{"healthcheck float", `healthcheck = { test = "x", retries = 1.5 }`, "", ""},
		{"healthcheck nested table", `healthcheck = { x = { y = "z" } }`, "", ""},
		{"healthcheck local date", `healthcheck = { test = "x", interval = 2024-01-02 }`, "services.db.healthcheck.interval", "err_field_healthcheck_value_type"},
		{"healthcheck local time", `healthcheck = { test = "x", interval = 10:00:00 }`, "services.db.healthcheck.interval", "err_field_healthcheck_value_type"},
		{"healthcheck local datetime", `healthcheck = { start_period = 2024-01-02T10:00:00 }`, "services.db.healthcheck.start_period", "err_field_healthcheck_value_type"},
		{"healthcheck offset datetime", `healthcheck = { start_period = 2024-01-02T10:00:00Z }`, "services.db.healthcheck.start_period", "err_field_healthcheck_value_type"},
		{"healthcheck date in array", `healthcheck = { test = ["CMD", 2024-01-02] }`, "services.db.healthcheck.test.1", "err_field_healthcheck_value_type"},
		{"healthcheck time in nested table", `healthcheck = { x = { y = 10:00:00 } }`, "services.db.healthcheck.x.y", "err_field_healthcheck_value_type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() + "\n[services.db]\nimage = \"redis\"\n" + tc.line + "\n"
			err := loadWS(t, body)
			if tc.wantLoc == "" {
				require.NoError(t, err)
				return
			}
			var ve *config.ValidationError
			require.True(t, errors.As(err, &ve), "err = %v, want *config.ValidationError", err)
			require.Len(t, ve.Errors, 1, "errors = %+v", ve.Errors)
			require.Equal(t, tc.wantLoc, strings.Join(ve.Errors[0].Loc, "."))
			require.Equal(t, tc.wantCode, ve.Errors[0].Code)
		})
	}
}
