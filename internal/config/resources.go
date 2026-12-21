package config

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Defaults cocoon writes for a [container.resources] field left out, or for a
// string field left empty. cpus and memory have none: Docker leaves them
// unlimited.
const (
	defaultStopGracePeriod = "30s"
	defaultShmSize         = "1gb"
	defaultPidsLimit       = 4096
	defaultNofileSoft      = 65536
	defaultNofileHard      = 1048576
)

// Bounds of [container.resources] cpus.
const (
	// Below it Docker's CPU quota (NanoCPUs × 100000 / 1e9) rounds down to 0,
	// which Docker reads as no limit.
	minCPUs = 0.00001
	// compose-go reads cpus as a float32: above it the value becomes +Inf and
	// Compose cannot read the file.
	maxCPUs = math.MaxFloat32
)

// ResourceLimits is [container.resources] with cocoon's defaults filled in:
// what the compose service gets. CPUs nil and Memory "" are not written.
type ResourceLimits struct {
	StopGracePeriod string
	ShmSize         string
	PidsLimit       int
	CPUs            *float64
	Memory          string
	NofileSoft      int
	NofileHard      int
}

// Effective returns the limits for the compose service: a field left out, or a
// string field left empty, takes cocoon's default. r may be nil.
func (r *Resources) Effective() ResourceLimits {
	l := ResourceLimits{
		StopGracePeriod: defaultStopGracePeriod,
		ShmSize:         defaultShmSize,
		PidsLimit:       defaultPidsLimit,
		CPUs:            nil,
		Memory:          "",
		NofileSoft:      defaultNofileSoft,
		NofileHard:      defaultNofileHard,
	}
	if r == nil {
		return l
	}
	if r.StopGracePeriod != nil && *r.StopGracePeriod != "" {
		l.StopGracePeriod = *r.StopGracePeriod
	}
	if r.ShmSize != nil && *r.ShmSize != "" {
		l.ShmSize = *r.ShmSize
	}
	if r.PidsLimit != nil {
		l.PidsLimit = *r.PidsLimit
	}
	if r.CPUs != nil {
		cpus := *r.CPUs
		l.CPUs = &cpus
	}
	if r.Memory != nil {
		l.Memory = *r.Memory
	}
	if r.NofileSoft != nil {
		l.NofileSoft = *r.NofileSoft
	}
	if r.NofileHard != nil {
		l.NofileHard = *r.NofileHard
	}
	return l
}

// validate accepts sizes Compose reads, Go durations (no d or w) and limits
// Docker takes, above 0,
// besides pids_limit -1 (no limit) and a stop_grace_period of 0 (no wait). An
// empty string field is left to Effective.
func (r *Resources) validate(a *Accumulator) {
	checkSize(a, r.ShmSize, "shm_size")
	checkSize(a, r.Memory, "memory")
	if s := r.StopGracePeriod; s != nil && *s != "" {
		if d, err := time.ParseDuration(*s); err != nil || d < 0 {
			a.AddCode("err_field_resources_duration", []any{*s}, "stop_grace_period")
		}
	}
	if p := r.PidsLimit; p != nil && *p <= 0 && *p != -1 {
		a.AddCode("err_field_resources_pids_limit", []any{*p}, "pids_limit")
	}
	if c := r.CPUs; c != nil && (math.IsNaN(*c) || *c < minCPUs || *c > maxCPUs) {
		a.AddCode("err_field_resources_cpus", []any{*c}, "cpus")
	}
	r.validateNofile(a)
}

// validateNofile reports a nofile value at or below 0, then soft above hard at
// the side written (nofile_soft when both are), a side left out taking its
// default.
func (r *Resources) validateNofile(a *Accumulator) {
	softOK := checkNofile(a, r.NofileSoft, defaultNofileSoft, "nofile_soft")
	hardOK := checkNofile(a, r.NofileHard, defaultNofileHard, "nofile_hard")
	if !softOK || !hardOK {
		return
	}
	if l := r.Effective(); l.NofileSoft > l.NofileHard {
		key := "nofile_soft"
		if r.NofileSoft == nil {
			key = "nofile_hard"
		}
		a.AddCode("err_field_resources_nofile_order",
			[]any{l.NofileSoft, l.NofileHard, defaultNofileSoft, defaultNofileHard}, key)
	}
}

func checkSize(a *Accumulator, s *string, key string) {
	if s == nil || *s == "" {
		return
	}
	if n, ok := parseByteSize(*s); !ok || n <= 0 {
		a.AddCode("err_field_resources_size", []any{*s}, key)
	}
}

// checkNofile reports a nofile value at or below 0 and returns whether the
// value, or its default when left out, can be compared.
func checkNofile(a *Accumulator, v *int, example int, key string) bool {
	if v == nil || *v > 0 {
		return true
	}
	a.AddCode("err_field_resources_nofile", []any{*v, example}, key)
	return false
}

var rxByteSize = regexp.MustCompile(`^(\d+\.?\d*|\.\d+)([eE][+-]?\d+)? ?([A-Za-z]*)$`)

// parseByteSize reads a size as compose-go v2.17.0 does (types/bytes.go), so
// cocoon refuses no size Compose reads and passes none Compose refuses.
func parseByteSize(s string) (int64, bool) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	m := rxByteSize.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	unit := strings.ToLower(m[3])
	multiplier := 1.0
	if unit != "" && unit != "b" {
		power := strings.IndexByte("kmgtp", unit[0]) + 1
		if power == 0 {
			return 0, false
		}
		if rest := unit[1:]; rest != "" && rest != "b" && rest != "ib" {
			return 0, false
		}
		multiplier = math.Pow(1024, float64(power))
	}
	amount, err := strconv.ParseFloat(m[1]+m[2], 64)
	if err != nil {
		return 0, false
	}
	bytes := amount * multiplier
	if bytes >= float64(1<<63) || (multiplier == 1 && bytes != math.Trunc(bytes)) {
		return 0, false
	}
	return int64(bytes), true
}
