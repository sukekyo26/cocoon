package site_test

import (
	"html"
	"io/fs"
	"net/url"
	"os"
	"path"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	scripts  = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>`)
	idAttr   = regexp.MustCompile(`<[a-z][^<>]* id="([^"]*)"`)
	hrefAttr = regexp.MustCompile(`<a [^<>]*?href="([^"]*)"`)
)

// TestPages checks what is published: site/ holds the drawn pages and nothing
// else, and each link between them leads to a page and a place in it. It needs
// the pages floe draws, so it runs from `just site-check` alone.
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
	ids, links := map[string]map[string]bool{}, map[string][]string{}
	site := os.DirFS(siteDir)
	picture := regexp.MustCompile(`^(ja|en)/images/[^/]+\.png$`)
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
