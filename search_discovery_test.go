package main

import (
	"encoding/xml"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchDiscovery(t *testing.T) {
	h := new(Store).handler()
	request := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w
	}
	home := request("/")
	body := home.Body.String()
	for _, want := range []string{`<link rel="canonical" href="https://crossingwatch.ie/">`, `<meta name="description" content=`, `South Dublin DART level crossing forecast`, "Serpentine Avenue", "Merrion Gates"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing public page detail %q", want)
		}
	}
	if home.Header().Get("X-Robots-Tag") != "" {
		t.Fatal("canonical homepage should be indexable")
	}
	robots := request("/robots.txt")
	if !strings.Contains(robots.Body.String(), "Sitemap: https://crossingwatch.ie/sitemap.xml") {
		t.Fatal("sitemap not discoverable from robots.txt")
	}
	var sitemap struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Location string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(request("/sitemap.xml").Body.Bytes(), &sitemap); err != nil || len(sitemap.URLs) != 1 || sitemap.URLs[0].Location != "https://crossingwatch.ie/" {
		t.Fatalf("bad sitemap %+v: %v", sitemap, err)
	}
	for _, path := range []string{"/?demo=1", "/api/forecast", "/api/debug?view=bundle", "/health"} {
		if request(path).Header().Get("X-Robots-Tag") != "noindex" {
			t.Fatalf("indexed noncanonical path %s", path)
		}
	}
}
