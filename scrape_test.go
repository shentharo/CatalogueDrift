package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMixedProviderRecovery(t *testing.T) {
	f := layout(filepath.Join(t.TempDir(), "Data"))
	if e := ensureDirs(f); e != nil {
		t.Fatal(e)
	}
	var fetches atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		io.WriteString(w, "<html><body><h1>Reading Light</h1><p>SKU: LAMP-441</p><p>Price: AUD 29.00</p></body></html>")
	}))
	defer source.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fc-fixture" {
			t.Error("wrong provider credential")
		}
		io.WriteString(w, `{"success":true,"data":{"markdown":"Desk lamp\nSKU: LAMP-441\nPrice: AUD 21.00","product":{"title":"Desk lamp","variants":[{"sku":"LAMP-441"}]}}}`)
	}))
	defer upstream.Close()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"done":true,"message":{"content":"{\"title\":\"Reading Light\",\"sku\":\"LAMP-441\",\"price\":\"AUD 29.00\",\"gtin\":\"invented\"}"}}`)
	}))
	defer model.Close()
	s := newScraper(f, "fc-fixture")
	s.fireURL = upstream.URL
	baseline, e := s.capture(context.Background(), scrapeInput{Provider: "Firecrawl", URL: "https://old.example/products/1"})
	if e != nil {
		t.Fatal(e)
	}
	in := scrapeInput{Provider: "Ollama", URL: source.URL + "/new/lights", Server: model.URL + "/bad", Model: "test"}
	run, e := s.capture(context.Background(), in)
	if e == nil || run == "" {
		t.Fatal(run, e)
	}
	path := filepath.Join(f.pages, run, "page.json")
	partial, e := readCapture(path)
	if e != nil || partial.State != "Partial" || !strings.Contains(partial.Text, "AUD 29.00") {
		t.Fatal(e, partial)
	}
	// New service instance after the interruption. Retry the model using the saved page.
	s = newScraper(f, "")
	in.Resume = run
	in.Server = model.URL
	if live := os.Getenv("DRIFT_LIVE_OLLAMA"); live != "" {
		in.Server = live
		in.Model = "qwen2.5:1.5b"
	}
	if _, e = s.capture(context.Background(), in); e != nil {
		t.Fatal(e)
	}
	after, e := readCapture(path)
	if e != nil {
		t.Fatal(e)
	}
	before, e := readCapture(filepath.Join(f.pages, baseline, "page.json"))
	if e != nil {
		t.Fatal(e)
	}
	if after.State != "Complete" || before.SKU == "" || after.SKU != before.SKU || after.GTIN != "" || after.Provider != "Ollama" || before.Provider != "Firecrawl" || fetches.Load() != 1 {
		t.Fatal(before, after, fetches.Load())
	}
	t.Logf("cross-provider match %s; new price %s; saved source fetched %d time", after.SKU, after.Price, fetches.Load())
	cat := &catalogue{root: f.pages, index: f.index, scraper: s}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/list", nil)
	r.URL.Path = "list"
	cat.ServeHTTP(w, r)
	var list struct{ Pages []capture }
	json.NewDecoder(w.Body).Decode(&list)
	if len(list.Pages) != 2 {
		t.Fatal(list)
	}
	if address := os.Getenv("DRIFT_TEST_COMPARE_ADDR"); address != "" {
		s.fireURL = upstream.URL
		mux := http.NewServeMux()
		mux.Handle("/compare/", http.StripPrefix("/compare/", cat))
		sv := http.Server{Addr: address, Handler: mux}
		go sv.ListenAndServe()
		defer sv.Close()
		time.Sleep(35 * time.Second)
	}
}
