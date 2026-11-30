package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type listing struct {
	addr, section *url.URL
	number        int
}

func cleanListing(u *url.URL) bool {
	if u.User != nil || u.Opaque != "" || strings.ContainsAny(u.Path, "\\%") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return false
	}
	for _, p := range strings.Split(u.Path, "/") {
		if p == "." || p == ".." {
			return false
		}
	}
	_, err := url.ParseQuery(u.RawQuery)
	return err == nil
}
func pageNumber(q url.Values) (int, bool) {
	vals, ok := q["page"]
	if !ok {
		return 1, true
	}
	if len(vals) != 1 {
		return 0, false
	}
	n, e := strconv.Atoi(vals[0])
	return n, e == nil && n > 0
}
func fieldAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}
func listingLinks(data string, current listing) []listing {
	doc, _ := html.Parse(strings.NewReader(data))
	out := []listing{}
	var walk func(*html.Node, bool, bool)
	walk = func(n *html.Node, category, pager bool) {
		if n.Type == html.ElementNode {
			classes := " " + strings.Join(strings.Fields(strings.ToLower(fieldAttr(n, "class"))), " ") + " "
			has := func(s string) bool { return strings.Contains(classes, " "+s+" ") }
			label := strings.ToLower(fieldAttr(n, "aria-label"))
			for _, word := range []string{"related", "recommendations", "breadcrumb", "upsell", "cross-sell", "sidebar", "site-menu"} {
				if strings.Contains(classes, word) || strings.Contains(label, word) {
					return
				}
			}
			switch n.Data {
			case "header", "footer", "aside", "script", "template", "style":
				return
			}
			pager = pager || has("pagination") || has("pager") || has("woocommerce-pagination") || strings.Contains(label, "pagination")
			if (n.Data == "nav" || fieldAttr(n, "role") == "navigation") && !pager {
				return
			}
			category = category || has("category-card") || has("product-category") || has("collection-card") || has("collection-list__item")
			if n.Data == "a" {
				raw := strings.TrimSpace(fieldAttr(n, "href"))
				ref, e := url.Parse(raw)
				if raw != "" && e == nil && cleanListing(ref) {
					u := current.addr.ResolveReference(ref)
					u.Fragment = ""
					u.RawFragment = ""
					if cleanListing(u) && strings.EqualFold(u.Host, current.addr.Host) && u.Scheme == current.addr.Scheme {
						q := u.Query()
						num, ok := pageNumber(q)
						q.Del("page")
						baseQ := current.section.Query()
						baseQ.Del("page")
						section := strings.TrimSuffix(current.section.Path, "/")
						candidate := strings.TrimSuffix(u.Path, "/")
						if ok && baseQ.Encode() == q.Encode() {
							next := strings.Contains(" "+strings.ToLower(fieldAttr(n, "rel"))+" ", " next ")
							if pager || next {
								if candidate != section && strings.HasPrefix(candidate, section+"/page/") && u.Query().Get("page") == "" {
									v := strings.TrimPrefix(candidate, section+"/page/")
									if parsed, err := strconv.Atoi(v); err == nil && strconv.Itoa(parsed) == v {
										num = parsed
										candidate = section
									}
								}
								if candidate == section && num > current.number {
									out = append(out, listing{u, current.section, num})
								}
							} else if category && strings.HasPrefix(candidate, section+"/") && candidate != section && num == 1 {
								out = append(out, listing{u, u, 1})
							}
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, category, pager)
		}
	}
	walk(doc, false, false)
	return out
}
func checkedFinal(requested *url.URL, b []byte) error {
	var result struct {
		Data struct {
			Metadata struct{ URL, SourceURL string }
		}
	}
	if json.Unmarshal(b, &result) != nil {
		return errors.New("unreadable Firecrawl response")
	}
	final := result.Data.Metadata.URL
	if final == "" {
		final = result.Data.Metadata.SourceURL
	}
	u, e := httpAddress(final)
	if e != nil || !cleanListing(u) || u.Scheme != requested.Scheme || !strings.EqualFold(u.Host, requested.Host) || strings.TrimSuffix(u.Path, "/") != strings.TrimSuffix(requested.Path, "/") || u.Query().Encode() != requested.Query().Encode() {
		return errors.New("the provider did not confirm the requested category address; stopping")
	}
	return nil
}
func (s *scraper) captureCategory(ctx context.Context, in scrapeInput) (string, string, error) {
	start, e := httpAddress(in.URL)
	if e != nil || !cleanListing(start) || path.Clean("/"+start.Path) == "/" {
		return "", "", errors.New("enter a direct category path, such as /collections/lamps")
	}
	start.Fragment = ""
	if in.Limit < 1 || in.Limit > 25 {
		return "", "", errors.New("choose a limit between 1 and 25 listing pages")
	}
	number, ok := pageNumber(start.Query())
	if !ok {
		return "", "", errors.New("invalid category page number")
	}
	local := *s
	client := *s.web
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	local.web = &client
	queue := []listing{{start, start, number}}
	seen := map[string]bool{}
	done := 0
	in.batch = "category-" + nonce(8)
	last := ""
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		key := *item.addr
		key.RawQuery = key.Query().Encode()
		if seen[key.String()] {
			continue
		}
		seen[key.String()] = true
		if done >= in.Limit {
			return last, fmt.Sprintf("Saved %d listing pages. Page limit reached.", done), nil
		}
		if done > 0 {
			select {
			case <-ctx.Done():
				return last, "", ctx.Err()
			case <-time.After(time.Second):
			}
		}
		in.URL = item.addr.String()
		run, err := local.capture(ctx, in)
		if err != nil {
			return last, "", fmt.Errorf("stopped after %d completed listing pages: %w", done, err)
		}
		last = run
		done++
		b, err := os.ReadFile(filepath.Join(s.root, run, "page.json"))
		if err != nil {
			return last, "", err
		}
		var saved page
		var body struct {
			Data struct{ HTML, RawHTML string }
		}
		if json.NewDecoder(bytes.NewReader(b)).Decode(&saved) != nil || json.Unmarshal(saved.Body, &body) != nil {
			return last, "", errors.New("cannot read saved listing")
		}
		source := body.Data.HTML
		if source == "" {
			source = body.Data.RawHTML
		}
		queue = append(queue, listingLinks(source, item)...)
	}
	return last, fmt.Sprintf("Saved %d category listing pages. No further eligible listing links found.", done), nil
}
