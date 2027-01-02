package site_test

import (
	"html"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const siteURL = "https://sukekyo26.github.io/cocoon/"

var (
	scripts  = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>`)
	idAttr   = regexp.MustCompile(`<[a-z][^<>]* id="([^"]*)"`)
	iconLink = regexp.MustCompile(`<link rel="icon"[^>]*>`)
	hrefAttr = regexp.MustCompile(`<a [^<>]*?href="([^"]*)"`)
)

// TestPages checks what is published: site/ holds the drawn pages and nothing
// else, and each link between them, and to them from cocoon and the READMEs,
// leads to a page and a place in it. It needs the pages floe draws, so it runs
// from `just site-check` alone.
func TestPages(t *testing.T) {
	t.Parallel()
	if os.Getenv("SITE_DRAWN") == "" {
		t.Skip("needs the drawn pages: run `just site-check`")
	}
	want := map[string]bool{"index.html": true}
	for _, lang := range []string{"ja", "en"} {
		for _, name := range pageNames(t, lang) {
			want[lang+"/"+name+".html"] = true
		}
	}
	ids, links, icons := map[string]map[string]bool{}, map[string][]string{}, map[string][]string{}
	site := os.DirFS(siteDir)
	picture := regexp.MustCompile(`^(ja|en)/images/[^/]+\.(png|svg)$`)
	require.NoError(t, fs.WalkDir(site, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !want[name] {
			if path.Ext(name) != ".yaml" && !picture.MatchString(name) {
				t.Errorf("site/%s would be published, and no page is drawn there: delete it", name)
			}
			return nil
		}
		b, err := fs.ReadFile(site, name)
		if err != nil {
			return err
		}
		body := scripts.ReplaceAllString(string(b), "")
		ids[name] = map[string]bool{"": true}
		icons[name] = iconLink.FindAllString(body, -1)
		for _, m := range idAttr.FindAllStringSubmatch(body, -1) {
			ids[name][html.UnescapeString(m[1])] = true
		}
		for _, m := range hrefAttr.FindAllStringSubmatch(body, -1) {
			links[name] = append(links[name], html.UnescapeString(m[1]))
		}
		return nil
	}))
	for page := range want {
		assert.Containsf(t, ids, page, "site/%s is not drawn", page)
		assert.NotEmptyf(t, links[page], "site/%s has no link", page)
		assert.Lenf(t, icons[page], 1, "site/%s must name one icon for the tab", page)
		assert.Equalf(t, icons["index.html"], icons[page], "site/%s has another icon than site/index.html", page)
	}
	for place, addresses := range siteAddresses(t) {
		for _, address := range addresses {
			page, id, _ := strings.Cut(address, "#")
			if page == "" {
				page = "index.html"
			}
			if !ids[page][id] {
				t.Errorf("%s: %s%s leads nowhere", place, siteURL, address)
			}
		}
	}
	for page, hrefs := range links {
		for _, href := range hrefs {
			u, err := url.Parse(href)
			if err != nil {
				t.Errorf("site/%s: %q is no link: %v", page, href, err)
				continue
			}
			if u.IsAbs() {
				continue
			}
			to := page
			if u.Path != "" {
				to = path.Join(path.Dir(page), u.Path)
			}
			if !ids[to][u.Fragment] {
				t.Errorf("site/%s: the link %s leads nowhere", page, href)
			}
		}
	}
}

// TestNoAddressInWrittenFiles keeps the site's address to what cocoon prints:
// the files it writes into a user's project hold none.
func TestNoAddressInWrittenFiles(t *testing.T) {
	t.Parallel()
	for place := range siteAddresses(t) {
		if strings.HasPrefix(place, "internal/") && place != "internal/i18n/messages_plugin.go" &&
			!strings.HasPrefix(place, "internal/cli/testdata/help/") {
			t.Errorf("%s holds an address of the docs site: only help and errors may give it", place)
		}
	}
}

// siteAddresses returns, by file, what follows siteURL in the addresses that
// the READMEs and cocoon's sources hold.
func siteAddresses(t *testing.T) map[string][]string {
	t.Helper()
	address := regexp.MustCompile(regexp.QuoteMeta(siteURL) + `([^\s"')\\]*)`)
	found := map[string][]string{}
	root := os.DirFS(filepath.Join("..", ".."))
	for _, top := range []string{"README.md", "docs/README.ja.md", "internal"} {
		before := len(found)
		require.NoError(t, fs.WalkDir(root, top, func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(root, name)
			if err != nil {
				return err
			}
			for _, m := range address.FindAllStringSubmatch(string(b), -1) {
				found[name] = append(found[name], m[1])
			}
			return nil
		}))
		require.Greaterf(t, len(found), before, "%s names no page of the site", top)
	}
	return found
}
