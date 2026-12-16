package aptbase

// MinimalBasePackages is the strict minimum apt set every cocoon-built
// image installs unconditionally. It is intentionally tiny: anything
// the user wants beyond this goes through `cocoon init`'s
// AptCategories picker (or by hand in [apt] packages).
//
// Most entries cover the boot sequence the plugin install scripts rely
// on; tzdata is for the running container:
//
//   - ca-certificates: required for any HTTPS in plugin install.sh
//     scripts, including curl|sh installers and apt mirrors over HTTPS.
//   - curl:            same plugins use it directly to fetch tarballs.
//   - locales:         locale-gen at image build is otherwise broken.
//   - sudo:            many plugins drop privileges with `sudo -u`,
//     and `cocoon exec` also relies on it for the container user.
//   - tzdata:          ubuntu images ship no zoneinfo, and without it any
//     TZ, [locale].timezone included, silently means UTC.
//
//nolint:gochecknoglobals // tabular configuration data, file-scoped by design.
var MinimalBasePackages = []string{
	"ca-certificates",
	"curl",
	"locales",
	"sudo",
	"tzdata",
}
