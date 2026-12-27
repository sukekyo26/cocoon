package resolve

import (
	"context"
	"encoding/xml"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

// sdkStableChannel is what the list calls its stable channel.
const sdkStableChannel = "channel-0"

// sdkRepository is the part of the list of Android SDK packages read here.
type sdkRepository struct {
	Packages []struct {
		Path     string    `xml:"path,attr"`
		Obsolete bool      `xml:"obsolete,attr"`
		Preview  *struct{} `xml:"revision>preview"` // the stable channel has previews too
		Channel  struct {
			Ref string `xml:"ref,attr"`
		} `xml:"channelRef"`
		Files []string `xml:"archives>archive>complete>url"`
	} `xml:"remotePackage"`
}

// sdkVersions returns the version of the package latest.field names, and the set
// of the versions of every package of its kind, that one included. It leaves out
// what is not stable, a preview, or obsolete, as the android-sdk install script
// does. It never falls back to an older version when the one asked for is not there.
func (r *Resolver) sdkVersions(
	ctx context.Context, src *plugin.VersionSource,
) (latest string, versions map[string]bool, err error) {
	l := src.Latest
	body, err := r.get(ctx, l.URL)
	if err != nil {
		return "", nil, err
	}
	var list sdkRepository
	if err := xml.Unmarshal(body, &list); err != nil {
		return "", nil, fmt.Errorf("%w: %s: %w: %s", ErrListFormat, l.URL, err, listFix)
	}
	name := regexp.QuoteMeta(path.Base(src.Checksum.AssetURL))
	file := regexp.MustCompile("^" + strings.ReplaceAll(name, regexp.QuoteMeta("${version}"), "([0-9]+)") + "$")
	kind, _, _ := strings.Cut(l.Field, ";")
	versions = map[string]bool{}
	for _, p := range list.Packages {
		pathKind, _, _ := strings.Cut(p.Path, ";")
		if pathKind != kind || p.Channel.Ref != sdkStableChannel || p.Preview != nil || p.Obsolete {
			continue
		}
		for _, f := range p.Files {
			m := file.FindStringSubmatch(f)
			if m == nil {
				continue
			}
			versions[m[1]] = true
			if p.Path == l.Field && latest == "" {
				latest = m[1]
			}
		}
	}
	if latest == "" {
		return "", nil, fmt.Errorf("%w: %s has no stable package %q with a file %s: %s",
			ErrListFormat, l.URL, l.Field, path.Base(src.Checksum.AssetURL), listFix)
	}
	return latest, versions, nil
}
