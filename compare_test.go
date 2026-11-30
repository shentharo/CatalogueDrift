package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, root, run, file, url, title, sku, words string) {
	t.Helper()
	markup := "<html><head><script type='application/ld+json'>{\"@type\":\"Product\",\"sku\":\"" + sku + "\"}</script></head><body><p>" + words + "</p></body></html>"
	body, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"html": markup, "metadata": map[string]any{"title": title}}})
	date := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if run != "alpha" {
		date = date.Add(24 * time.Hour)
	}
	if err := store(filepath.Join(root, run, file+".json"), page{url, date, body}); err != nil {
		t.Fatal(err)
	}
}
func TestSavedPageComparison(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "alpha", "a", "https://old.example/boots/10", "Winter boot", "B10", "Insulated leather")
	fixture(t, root, "beta", "b", "https://new.example/shop/77", "Alpine footwear", "B10", "Warm waterproof upper")
	fixture(t, root, "beta", "c", "https://new.example/sale", "Clearance", "", "Sale text")
	fixture(t, root, "gamma", "d", "https://old.example/boots/10", "Winter boot updated", "B10", "Revised lining")
	c := &catalogue{root: root}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/list", nil)
	r.URL.Path = "list"
	c.ServeHTTP(w, r)
	var list struct{ Pages []capture }
	if e := json.Unmarshal(w.Body.Bytes(), &list); e != nil || len(list.Pages) != 4 {
		t.Fatal(e, w.Body.String())
	}
	p, e := readCapture(filepath.Join(root, "alpha", "a.json"))
	if e != nil || p.SKU != "B10" || strings.TrimSpace(p.Text) != "Insulated leather" {
		t.Fatal(e, p)
	}
	if addr := os.Getenv("DRIFT_COMPARE_UI_TEST"); addr != "" {
		mux := http.NewServeMux()
		mux.Handle("/compare/", http.StripPrefix("/compare/", c))
		srv := http.Server{Addr: addr, Handler: mux}
		go srv.ListenAndServe()
		defer srv.Close()
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		select {
		case <-stop:
		case <-time.After(55 * time.Second):
		}
	}
}
