package config_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
)

func resourcesWorkspace(body string) string {
	return containerWorkspace("\n[container.resources]\n" + body + "\n")
}

// TestResourcesValidate pins the [container.resources] rule: what Compose
// reads and Docker takes as a limit, above 0, besides pids_limit -1 and a
// stop_grace_period of 0; an empty string field is left out.
func TestResourcesValidate(t *testing.T) {
	t.Parallel()
	const (
		size     = "err_field_resources_size"
		duration = "err_field_resources_duration"
		pids     = "err_field_resources_pids_limit"
		nofile   = "err_field_resources_nofile"
		cpus     = "err_field_resources_cpus"
		order    = "err_field_resources_nofile_order"
	)
	maxF32 := strconv.FormatFloat(math.MaxFloat32, 'g', -1, 64)
	aboveMaxF32 := strconv.FormatFloat(math.Nextafter(math.MaxFloat32, math.Inf(1)), 'g', -1, 64)
	cases := []struct {
		name, body, code, key string
	}{
		// sizes: shm_size and memory share one reader
		{"size-default", `shm_size = "1gb"`, "", ""},
		{"size-upper-unit", `shm_size = "1GB"`, "", ""},
		{"size-short-unit", `memory = "512m"`, "", ""},
		{"size-ib-unit", `memory = "1GiB"`, "", ""},
		{"size-one-space", `shm_size = "1 gb"`, "", ""},
		{"size-fraction-of-unit", `shm_size = ".5g"`, "", ""},
		{"size-exponent", `shm_size = "1e3"`, "", ""},
		{"size-plus-integer", `shm_size = "+1024"`, "", ""},
		{"size-whole-bytes-with-point", `shm_size = "1.0"`, "", ""},
		{"size-whole-bytes-with-point-b", `memory = "1.0b"`, "", ""},
		{"size-empty-is-left-out", `shm_size = ""`, "", ""},
		{"memory-empty-is-left-out", `memory = ""`, "", ""},
		{"size-word", `shm_size = "abc"`, size, "shm_size"},
		{"size-zero", `shm_size = "0"`, size, "shm_size"},
		{"size-zero-with-unit", `memory = "0g"`, size, "memory"},
		{"size-rounds-to-zero", `memory = "0.0001k"`, size, "memory"},
		{"size-negative", `memory = "-1"`, size, "memory"},
		{"size-signed-unit", `shm_size = "+1g"`, size, "shm_size"},
		{"size-fraction-of-bytes", `shm_size = "0.5"`, size, "shm_size"},
		{"size-fraction-of-b", `shm_size = "1.5b"`, size, "shm_size"},
		{"size-two-spaces", `shm_size = "1  gb"`, size, "shm_size"},
		{"size-trailing-space", `shm_size = "1g "`, size, "shm_size"},
		{"size-unknown-unit", `shm_size = "1eb"`, size, "shm_size"},
		{"size-overflow", `memory = "9223372036854775808"`, size, "memory"},
		// durations
		{"duration-default", `stop_grace_period = "30s"`, "", ""},
		{"duration-compound", `stop_grace_period = "1m30s"`, "", ""},
		{"duration-fraction", `stop_grace_period = "1.5s"`, "", ""},
		{"duration-millis", `stop_grace_period = "500ms"`, "", ""},
		{"duration-plus", `stop_grace_period = "+1s"`, "", ""},
		{"duration-largest", `stop_grace_period = "2562047h"`, "", ""},
		{"duration-zero-bare", `stop_grace_period = "0"`, "", ""},
		{"duration-zero", `stop_grace_period = "0s"`, "", ""},
		{"duration-minus-zero", `stop_grace_period = "-0s"`, "", ""},
		{"duration-empty-is-left-out", `stop_grace_period = ""`, "", ""},
		{"duration-word", `stop_grace_period = "abc"`, duration, "stop_grace_period"},
		{"duration-negative", `stop_grace_period = "-1s"`, duration, "stop_grace_period"},
		{"duration-no-unit", `stop_grace_period = "30"`, duration, "stop_grace_period"},
		{"duration-upper-unit", `stop_grace_period = "1H"`, duration, "stop_grace_period"},
		{"duration-days", `stop_grace_period = "1d"`, duration, "stop_grace_period"},
		{"duration-weeks", `stop_grace_period = "1w"`, duration, "stop_grace_period"},
		{"duration-space", `stop_grace_period = "1 s"`, duration, "stop_grace_period"},
		{"duration-overflow", `stop_grace_period = "2562048h"`, duration, "stop_grace_period"},
		// pids_limit
		{"pids-default", "pids_limit = 4096", "", ""},
		{"pids-one", "pids_limit = 1", "", ""},
		{"pids-largest", "pids_limit = 9223372036854775807", "", ""},
		{"pids-no-limit", "pids_limit = -1", "", ""},
		{"pids-zero", "pids_limit = 0", pids, "pids_limit"},
		{"pids-minus-two", "pids_limit = -2", pids, "pids_limit"},
		// cpus
		{"cpus-integer", "cpus = 2", "", ""},
		{"cpus-half", "cpus = 0.5", "", ""},
		{"cpus-lowest", "cpus = 0.00001", "", ""},
		{"cpus-below-docker-minimum", "cpus = 0.001", "", ""},
		{"cpus-above-host", "cpus = 1000.0", "", ""},
		{"cpus-largest", "cpus = " + maxF32, "", ""},
		{"cpus-zero", "cpus = 0", cpus, "cpus"},
		{"cpus-zero-float", "cpus = 0.0", cpus, "cpus"},
		{"cpus-negative", "cpus = -1", cpus, "cpus"},
		{"cpus-quota-rounds-to-zero", "cpus = 0.0000099", cpus, "cpus"},
		{"cpus-tiny", "cpus = 1e-7", cpus, "cpus"},
		{"cpus-above-float32", "cpus = " + aboveMaxF32, cpus, "cpus"},
		{"cpus-inf", "cpus = inf", cpus, "cpus"},
		{"cpus-minus-inf", "cpus = -inf", cpus, "cpus"},
		{"cpus-nan", "cpus = nan", cpus, "cpus"},
		// nofile
		{"nofile-defaults", "nofile_soft = 65536\nnofile_hard = 1048576", "", ""},
		{"nofile-equal", "nofile_soft = 100\nnofile_hard = 100", "", ""},
		{"nofile-soft-only", "nofile_soft = 131072", "", ""},
		{"nofile-soft-zero", "nofile_soft = 0", nofile, "nofile_soft"},
		{"nofile-hard-negative", "nofile_hard = -1", nofile, "nofile_hard"},
		{"nofile-soft-above-hard", "nofile_soft = 2000000\nnofile_hard = 1", order, "nofile_soft"},
		{"nofile-soft-only-above-default-hard", "nofile_soft = 2000000", order, "nofile_soft"},
		{"nofile-hard-only-below-default-soft", "nofile_hard = 1", order, "nofile_hard"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, resourcesWorkspace(tc.body))
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var v *config.ValidationError
			require.ErrorAs(t, err, &v)
			require.Len(t, v.Errors, 1)
			require.Equal(t, tc.code, v.Errors[0].Code)
			require.Equal(t, []string{"container", "resources", tc.key}, v.Errors[0].Loc)
		})
	}
}

// TestResourcesEffective pins Effective's contract: cocoon's defaults for a
// nil table, a field left out and an empty string field; cpus and memory stay
// unwritten unless set.
func TestResourcesEffective(t *testing.T) {
	t.Parallel()
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }
	half := 0.5
	defaults := config.ResourceLimits{
		StopGracePeriod: "30s", ShmSize: "1gb", PidsLimit: 4096,
		CPUs: nil, Memory: "", NofileSoft: 65536, NofileHard: 1048576,
	}
	cases := []struct {
		name string
		in   *config.Resources
		want config.ResourceLimits
	}{
		{"nil", nil, defaults},
		{"left-out", &config.Resources{}, defaults},
		{"empty-strings", &config.Resources{ShmSize: str(""), StopGracePeriod: str(""), Memory: str("")}, defaults},
		{"one-side", &config.Resources{NofileSoft: num(131072)}, config.ResourceLimits{
			StopGracePeriod: "30s", ShmSize: "1gb", PidsLimit: 4096,
			CPUs: nil, Memory: "", NofileSoft: 131072, NofileHard: 1048576,
		}},
		{"all-set", &config.Resources{
			ShmSize: str("2gb"), PidsLimit: num(-1), StopGracePeriod: str("0s"), CPUs: &half,
			Memory: str("8g"), NofileSoft: num(100), NofileHard: num(200),
		}, config.ResourceLimits{
			StopGracePeriod: "0s", ShmSize: "2gb", PidsLimit: -1,
			CPUs: &half, Memory: "8g", NofileSoft: 100, NofileHard: 200,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.in.Effective())
		})
	}
}
