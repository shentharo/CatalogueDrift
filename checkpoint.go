package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const scrapeURL = "https://api.firecrawl.dev/v2/scrape"

type page struct {
	URL   string          `json:"url"`
	Saved time.Time       `json:"saved"`
	Body  json.RawMessage `json:"response"`
}

func nonce(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}
func fingerprint(v []byte) string { return fmt.Sprintf("%x", sha256.Sum256(v)) }
func bounded(r io.Reader, max int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("page exceeds checkpoint size limit")
	}
	return b, e
}
func store(path string, p page) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".saving-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(p)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
func valid(body []byte) bool {
	var v struct {
		Success bool
		Data    *struct {
			Metadata struct{ StatusCode int }
			Error    string
		}
	}
	return json.Unmarshal(body, &v) == nil && v.Success && v.Data != nil && v.Data.Error == "" && v.Data.Metadata.StatusCode < 400
}
func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"success": false, "error": msg})
}
