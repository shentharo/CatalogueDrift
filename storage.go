package main

import (
	"encoding/json"

	"fmt"

	"os"
	"path/filepath"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

type folders struct{ data, catalogue, pages, settings, index string }

func layout(data string) folders {
	return folders{data: data, catalogue: filepath.Join(data, "Catalogue"), pages: filepath.Join(data, "Saved pages"), settings: filepath.Join(data, "Settings"), index: filepath.Join(data, "Database", "captures.db")}
}
func openIndex(path string) (*bolt.DB, error) {
	return bolt.Open(path, 0600, &bolt.Options{Timeout: 3 * time.Second})
}
func ensureDirs(f folders) error {
	for _, p := range []string{f.catalogue, f.pages, f.settings, filepath.Dir(f.index)} {
		if e := os.MkdirAll(p, 0700); e != nil {
			return e
		}
	}
	db, e := openIndex(f.index)
	if e != nil {
		return e
	}
	defer db.Close()
	return db.Update(func(tx *bolt.Tx) error { _, e := tx.CreateBucketIfNotExists([]byte("captures")); return e })
}

type indexed struct {
	Size, Modified int64
	Capture        capture
}

func (s *catalogue) scanIndex() (entries []capture, files map[string]string, skipped int, err error) {
	entries = []capture{}
	files = map[string]string{}
	dir, e := os.ReadDir(s.root)
	if e != nil {
		return nil, nil, 0, e
	}
	scan := func(bucket *bolt.Bucket) error {
		for _, run := range dir {
			if !run.IsDir() {
				continue
			}
			pages, e := os.ReadDir(filepath.Join(s.root, run.Name()))
			if e != nil {
				return e
			}
			for _, file := range pages {
				if !file.Type().IsRegular() || !strings.HasSuffix(file.Name(), ".json") {
					continue
				}
				rel := run.Name() + "/" + file.Name()
				path := filepath.Join(s.root, filepath.FromSlash(rel))
				st, e := file.Info()
				if e != nil {
					skipped++
					continue
				}
				var row indexed
				if bucket == nil || json.Unmarshal(bucket.Get([]byte(rel)), &row) != nil || row.Capture.Provider == "" || row.Size != st.Size() || row.Modified != st.ModTime().UnixNano() {
					c, e := readCapture(path)
					if e != nil || c.URL == "" {
						skipped++
						continue
					}
					c.Text = ""
					c.ID = fingerprint([]byte(rel))
					row = indexed{st.Size(), st.ModTime().UnixNano(), c}
					if bucket != nil {
						raw, e := json.Marshal(row)
						if e != nil {
							return e
						}
						if e = bucket.Put([]byte(rel), raw); e != nil {
							return e
						}
					}
				}
				entries = append(entries, row.Capture)
				files[row.Capture.ID] = path
			}
		}
		return nil
	}
	if s.index == "" {
		err = scan(nil)
		return
	}
	db, e := openIndex(s.index)
	if e != nil {
		return nil, nil, 0, e
	}
	defer db.Close()
	err = db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("captures"))
		if b == nil {
			return fmt.Errorf("capture index missing")
		}
		return scan(b)
	})
	return
}
