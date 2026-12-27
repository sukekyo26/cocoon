package config_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
)

func sharedImageWorkspace(name string, certs bool) *config.Workspace {
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "debian", ImageVersion: "13", SharedImage: &name,
		},
	}
	if certs {
		ws.Certificates = &config.CertificatesSpec{Enable: &certs}
	}
	return ws
}

// TestValidate_SharedImage pins that shared_image takes an image name without a
// tag or digest, and nothing the compose file would read another way.
func TestValidate_SharedImage(t *testing.T) {
	t.Parallel()
	const badName = "err_field_shared_image_name"
	for _, tc := range []struct {
		name  string
		image string
		certs bool
		code  string
	}{
		{"registry and path", "ghcr.io/org/app-dev", false, ""},
		{"port", "localhost:5000/app", false, ""},
		{"host with a dash and a port", "my-registry.example.com:443/a/b_c/d__e.f--g", false, ""},
		{"Docker Hub", "org/app", false, ""},
		{"tag", "ghcr.io/org/app:latest", false, badName},
		{"tag after a port", "localhost:5000/app:1", false, badName},
		{"name with a tag only", "app:5000", false, badName},
		{"digest", "ghcr.io/org/app@sha256:0123456789abcdef", false, badName},
		{"empty", "", false, badName},
		{"upper case", "ghcr.io/Org/app", false, badName},
		{"scheme", "https://ghcr.io/org/app", false, badName},
		{"final slash", "ghcr.io/org/", false, badName},
		{"empty part", "ghcr.io//app", false, badName},
		{"variable", "ghcr.io/${ORG}/app", false, badName},
		{"space", "ghcr.io/org/app ", false, badName},
		{"newline", "ghcr.io/org/app\n", false, badName},
		{"with certificates", "ghcr.io/org/app", true, "err_field_shared_image_vs_certificates"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := sharedImageWorkspace(tc.image, tc.certs).Validate("cocoon.toml")
			if tc.code == "" {
				if err != nil {
					t.Fatalf("Validate(%q) = %v, want nil", tc.image, err)
				}
				return
			}
			var ve *config.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("Validate(%q) = %v, want a ValidationError", tc.image, err)
			}
			if len(ve.Errors) != 1 || ve.Errors[0].Code != tc.code ||
				!slices.Equal(ve.Errors[0].Loc, []string{"container", "shared_image"}) {
				t.Errorf("errors = %+v, want one %s at container.shared_image", ve.Errors, tc.code)
			}
		})
	}
}
