package dockerfile

import "strings"

// curlLimits bound a download that stops: 30 seconds to connect, then 60
// seconds without a byte. A slow download goes on as long as anything comes.
// Each try of a curl with --retry has them anew.
var curlLimits = [...]struct{ option, value string }{
	{"connect-timeout", "30"},
	{"speed-limit", "1"},
	{"speed-time", "60"},
}

// curlLimitFlags returns curlLimits as command-line flags, for a curl outside
// the plugins' RUNs.
func curlLimitFlags() string {
	flags := make([]string, 0, len(curlLimits))
	for _, l := range curlLimits {
		flags = append(flags, "--"+l.option+" "+l.value)
	}
	return strings.Join(flags, " ")
}

// curlrcCopy returns the COPY that puts curlLimits in the plugin-scripts stage
// as /.curlrc. As a config file they also reach the curl inside an installer
// that a plugin pipes to a shell.
func curlrcCopy() string {
	var b strings.Builder
	b.WriteString("COPY --chmod=644 <<'COCOON_CURLRC_EOF' /.curlrc\n")
	for _, l := range curlLimits {
		b.WriteString(l.option + " = " + l.value + "\n")
	}
	b.WriteString("COCOON_CURLRC_EOF")
	return b.String()
}

// curlHomeEnv points curl at the mounted .curlrc. With CURL_HOME set, curl
// reads no other config file, so it is left empty (which curl takes as unset)
// for a user who has their own, such as one with a company's certificate.
const curlHomeEnv = `CURL_HOME="$([ -e ~/.curlrc ] || [ -e ~/.config/curlrc ] || echo /run/cocoon-curl)"`
