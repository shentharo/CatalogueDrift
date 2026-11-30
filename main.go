package main

import (
	_ "embed"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

//go:embed LICENSE
var license string

//go:embed THIRD-PARTY-NOTICES
var notices string

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	data := flag.String("data", filepath.Join(filepath.Dir(exe), "Data"), "folder for saved captures and database")
	noBrowser := flag.Bool("no-browser", false, "print the local address without opening a browser")
	licenses := flag.Bool("licenses", false, "print software licenses")
	flag.Parse()
	if *licenses {
		fmt.Print(license, "\n", notices)
		return nil
	}
	f := layout(*data)
	if err := ensureDirs(f); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	prefix := "/" + nonce(24) + "/"
	address := "http://" + listener.Addr().String() + prefix
	mux := http.NewServeMux()
	mux.Handle(prefix, http.StripPrefix(prefix, &catalogue{root: f.pages, index: f.index, scraper: newScraper(f, os.Getenv("FIRECRAWL_API_KEY"))}))
	fmt.Printf("Catalogue Drift\nOpen %s\nSaved captures: %s\nKeep this window open while using the app.\n", address, *data)
	if !*noBrowser {
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
		} else {
			cmd = exec.Command("xdg-open", address)
		}
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
		}
	}
	server := http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return server.Serve(listener)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
