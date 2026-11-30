package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

//go:embed compare.html
var comparisonUI []byte

//go:embed fly-in.png
var flyInFrames []byte

type capture struct {
	Group                                                                    string
	ID, Run, URL, Title, SKU, GTIN, Provider, State, Price, Model, Requested string
	Saved                                                                    time.Time
	Text                                                                     string `json:",omitempty"`
}
type catalogue struct {
	scraper *scraper
	index   string
	root    string
	mu      sync.RWMutex
	files   map[string]string
}

func field(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }
func readCapture(path string) (capture, error) {
	var c capture
	f, e := os.Open(path)
	if e != nil {
		return c, e
	}
	defer f.Close()
	var record struct {
		URL      string
		Saved    time.Time
		Response struct {
			CategoryBatch          string
			Provider, State, Model string
			Extracted              *extraction
			Data                   struct {
				Metadata struct {
					Title string
					URL   string
				}
				Markdown, HTML, RawHTML string
				Product                 struct {
					Title    string
					Variants []struct{ SKU, GTIN string }
				}
			}
		}
	}
	if e = json.NewDecoder(f).Decode(&record); e != nil {
		return c, e
	}
	d := record.Response.Data
	c = capture{ID: fingerprint([]byte(path)), Run: filepath.Base(filepath.Dir(path)), URL: record.URL, Requested: record.URL, Saved: record.Saved, Title: d.Metadata.Title, Text: d.Markdown}
	if d.Metadata.URL != "" {
		c.URL = d.Metadata.URL
	}
	if d.Product.Title != "" {
		c.Title = d.Product.Title
	}
	skus, gtins := map[string]bool{}, map[string]bool{}
	add := func(m map[string]bool, s string) {
		if s = strings.TrimSpace(s); s != "" {
			m[s] = true
		}
	}
	multi := len(d.Product.Variants) > 1
	for _, v := range d.Product.Variants {
		add(skus, v.SKU)
		add(gtins, v.GTIN)
	}
	source := d.HTML
	if source == "" {
		source = d.RawHTML
	}
	if source != "" {
		doc, _ := html.Parse(strings.NewReader(source))
		var lines strings.Builder
		var products int
		var structured func(any)
		structured = func(x any) {
			switch n := x.(type) {
			case []any:
				for _, v := range n {
					structured(v)
				}
			case map[string]any:
				types, _ := n["@type"].([]any)
				types = append(types, n["@type"])
				for _, typ := range types {
					if strings.EqualFold(field(typ), "Product") {
						products++
						add(skus, field(n["sku"]))
						for _, key := range []string{"gtin", "gtin8", "gtin12", "gtin13", "gtin14"} {
							add(gtins, field(n[key]))
						}
						break
					}
				}
				for _, v := range n {
					structured(v)
				}
			}
		}
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n == nil {
				return
			}
			if n.Type == html.ElementNode {
				switch n.Data {
				case "script":
					for _, a := range n.Attr {
						if a.Key == "type" && strings.EqualFold(strings.TrimSpace(a.Val), "application/ld+json") && n.FirstChild != nil {
							var x any
							if json.Unmarshal([]byte(n.FirstChild.Data), &x) == nil {
								structured(x)
							}
						}
					}
					return
				case "head", "style", "noscript", "template", "svg":
					if n.Data == "head" {
						for k := n.FirstChild; k != nil; k = k.NextSibling {
							if k.Type == html.ElementNode && k.Data == "script" {
								walk(k)
							}
						}
					}
					return
				case "section", "article", "p", "div", "li", "br", "tr", "h1", "h2", "h3":
					lines.WriteByte('\n')
				}
			}
			if n.Type == html.TextNode {
				lines.WriteString(n.Data)
				lines.WriteByte(' ')
			}
			for k := n.FirstChild; k != nil; k = k.NextSibling {
				walk(k)
			}
			if n.Type == html.ElementNode && (n.Data == "div" || n.Data == "p" || n.Data == "li") {
				lines.WriteByte('\n')
			}
		}
		walk(doc)
		if c.Text == "" {
			c.Text = lines.String()
		}
		multi = multi || products > 1
	}
	if !multi {
		if len(skus) == 1 {
			for k := range skus {
				c.SKU = k
			}
		}
		if len(gtins) == 1 {
			for k := range gtins {
				c.GTIN = k
			}
		}
	}
	c.Provider = record.Response.Provider
	if c.Provider == "" {
		c.Provider = "Firecrawl"
	}
	c.State = record.Response.State
	c.Model = record.Response.Model
	if x := record.Response.Extracted; x != nil {
		if x.Title != "" {
			c.Title = x.Title
		}
		if !multi {
			if c.SKU == "" {
				c.SKU = x.SKU
			}
			if c.GTIN == "" {
				c.GTIN = x.GTIN
			}
		}
		c.Price = x.Price
	}
	c.Group = record.Response.CategoryBatch
	if c.Group != "" {
		c.SKU = ""
		c.GTIN = ""
	}
	return c, nil
}
func (s *catalogue) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "capture" && s.scraper != nil {
		s.scraper.handle(w, r)
		return
	}
	if r.Method != "GET" {
		http.Error(w, "GET required", 405)
		return
	}
	switch r.URL.Path {
	case "fly-in.png":
		w.Header().Set("Content-Type", "image/png")
		w.Write(flyInFrames)
	case "":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self'; connect-src 'self'; base-uri 'none'")
		w.Write(comparisonUI)
	case "settings":
		var prefs struct {
			Server string `json:"halo_base"`
			Model  string `json:"halo_model"`
		}
		if s.scraper != nil {
			if b, e := os.ReadFile(s.scraper.workspace); e == nil {
				json.Unmarshal(b, &prefs)
			}
		}
		if prefs.Server == "" {
			prefs.Server = os.Getenv("OLLAMA_HOST")
			if prefs.Server == "" {
				prefs.Server = "http://localhost:11434"
			} else if !strings.Contains(prefs.Server, "://") {
				prefs.Server = "http://" + prefs.Server
			}
		}
		if prefs.Model == "" {
			prefs.Model = os.Getenv("DRIFT_MODEL")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(prefs)
	case "list":
		entries, files, skipped, e := s.scanIndex()
		if e != nil {
			http.Error(w, "Cannot read the saved page database", 500)
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Saved.Before(entries[j].Saved) })
		s.mu.Lock()
		s.files = files
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"pages": entries, "skipped": skipped})
	case "page":
		s.mu.RLock()
		path := s.files[r.URL.Query().Get("id")]
		s.mu.RUnlock()
		if path == "" {
			http.NotFound(w, r)
			return
		}
		c, e := readCapture(path)
		if e != nil {
			http.Error(w, "Could not read saved page", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c)
	default:
		http.NotFound(w, r)
	}
}
