package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestForwardCategoryOnly(t *testing.T) {
	for _, provider := range []string{"Firecrawl", "Ollama"} {
		t.Run(provider, func(t *testing.T) {
			visited := []string{}
			fixture := func(p string) string {
				visited = append(visited, p)
				switch p {
				case "/shop/lamps":
					return `<main><h1>Lamps</h1><nav><a href="/">Home</a></nav><a class="category-card" href="/shop/chairs">Chairs</a><a href="/products/bulb">Bulb</a><aside><a class="category-card" href="/shop/lamps/promo">Promo</a></aside><a class="category-card" href="/shop/lamps/desk">Desk lamps</a><a class="category-card" href="https://external.invalid/shop/lamps/offsite">Offsite</a><div class="pagination"><a href="?page=2">Next</a><a href="?category=all&page=2">View all</a></div></main>`
				case "/shop/lamps/desk":
					return "<h1>Desk lamps</h1>"
				case "/shop/lamps?page=2":
					return `<h1>More lamps</h1><a rel="next" href="/shop/lamps?page=1">Back</a>`
				default:
					t.Errorf("out-of-scope request %s", p)
					return "Unexpected"
				}
			}
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, fixture(r.URL.RequestURI())) }))
			defer site.Close()
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/chat" {
					io.WriteString(w, `{"done":true,"message":{"content":"{\"title\":\"\",\"sku\":\"\",\"gtin\":\"\",\"price\":\"\"}"}}`)
					return
				}
				var in struct{ URL string }
				json.NewDecoder(r.Body).Decode(&in)
				p := strings.TrimPrefix(in.URL, site.URL)
				markup := fixture(p)
				json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"html": markup, "metadata": map[string]any{"url": in.URL}}})
			}))
			defer mock.Close()
			f := layout(filepath.Join(t.TempDir(), "Data"))
			if err := ensureDirs(f); err != nil {
				t.Fatal(err)
			}
			s := newScraper(f, "fc-fixture")
			s.fireURL = mock.URL
			in := scrapeInput{Provider: provider, URL: site.URL + "/shop/lamps", Limit: 8, Model: "local", Server: mock.URL}
			_, msg, e := s.captureCategory(context.Background(), in)
			if e != nil || !strings.Contains(msg, "Saved 3") || !reflect.DeepEqual(visited, []string{"/shop/lamps", "/shop/lamps/desk", "/shop/lamps?page=2"}) {
				t.Fatal(msg, e, visited)
			}
			cat := &catalogue{root: f.pages, index: f.index}
			rows, _, _, e := cat.scanIndex()
			if e != nil || len(rows) != 3 {
				t.Fatal(rows, e)
			}
			for _, r := range rows {
				if r.Group == "" || r.Group != rows[0].Group {
					t.Fatal("missing batch", r)
				}
			}
			in.URL = site.URL + "/"
			if _, _, e = s.captureCategory(context.Background(), in); e == nil {
				t.Fatal("accepted homepage")
			}
			in.URL = site.URL + "/shop/lamps"
			in.Limit = 1
			_, msg, e = s.captureCategory(context.Background(), in)
			if e != nil || len(visited) != 4 || !strings.Contains(msg, "limit reached") {
				t.Fatal(msg, e, visited)
			}
		})
	}
}
func TestScopeRedirectAndFilters(t *testing.T) {
	u, _ := httpAddress("https://example.test/shop?cat=lamps")
	if checkedFinal(u, []byte(`{"data":{"metadata":{"url":"https://example.test/shop"}}}`)) == nil {
		t.Fatal("accepted lost category filter")
	}
	l := listing{u, u, 1}
	links := listingLinks(`<nav class="pagination"><a href="?page=2">LOST FILTER</a><a href="?cat=lamps&page=2">next</a><a href="/shop/chairs?page=3&cat=lamps">sibling</a></nav>`, l)
	if len(links) != 1 || links[0].number != 2 {
		t.Fatal(fmt.Sprint(links))
	}
}
