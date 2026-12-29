package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gokerDEV/geticon"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "fetch":
		runFetch(os.Args[2:])
	case "inspect":
		runInspect(os.Args[2:])
	case "serve":
		runServe(os.Args[2:])
	case "-h", "--help", "help":
		printUsage()
	default:
		// Shorthand: `geticon github.com` -> `geticon fetch github.com`
		runFetch(os.Args[1:])
	}
}

func printUsage() {
	fmt.Print(`geticon v2.0 — zero-dependency website favicon extractor (CLI & self-hosted server)

Usage:
  geticon fetch <domain-or-url> [-o output.png] [--convert-ico=true]
  geticon inspect <domain-or-url>
  geticon serve [--addr :8080] [--ttl 6h] [--convert-ico=true]

Examples:
  geticon fetch github.com -o github.png
  geticon inspect goker.dev
  geticon serve --addr :8080
`)
}

func runFetch(args []string) {
	fs := flag.NewFlagSet("fetch", flag.ExitOnError)
	outPath := fs.String("o", "", "output file path (defaults to <domain>.<ext>)")
	convertICO := fs.Bool("convert-ico", true, "convert .ico frames to PNG in-memory")
	timeout := fs.Duration("timeout", 8*time.Second, "HTTP timeout")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "error: provide a domain or URL")
		os.Exit(1)
	}

	client := geticon.NewClient(geticon.Options{
		Timeout:    *timeout,
		ConvertICO: *convertICO,
	})
	ctx, cancel := context.WithTimeout(context.Background(), *timeout*2)
	defer cancel()

	res, err := client.Fetch(ctx, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	dest := *outPath
	if dest == "" {
		ext := extFromContentType(res.ContentType)
		dest = strings.ReplaceAll(res.Domain, ".", "-") + ext
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil && filepath.Dir(dest) != "." {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(dest, res.Data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("saved %s (%s, %d bytes, fallback=%v)\n", dest, res.ContentType, len(res.Data), res.IsFallback)
}

func runInspect(args []string) {
	fs := flag.NewFlagSet("inspect", flag.ExitOnError)
	timeout := fs.Duration("timeout", 8*time.Second, "HTTP timeout")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "error: provide a domain or URL")
		os.Exit(1)
	}

	client := geticon.NewClient(geticon.Options{Timeout: *timeout})
	ctx, cancel := context.WithTimeout(context.Background(), *timeout*2)
	defer cancel()

	candidates, err := client.Discover(ctx, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(candidates)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	ttl := fs.Duration("ttl", 6*time.Hour, "in-memory cache TTL")
	convertICO := fs.Bool("convert-ico", true, "convert .ico frames to PNG")
	timeout := fs.Duration("timeout", 8*time.Second, "upstream HTTP timeout")
	_ = fs.Parse(args)

	client := geticon.NewClient(geticon.Options{
		Timeout:    *timeout,
		CacheTTL:   *ttl,
		ConvertICO: *convertICO,
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})

	mux.HandleFunc("/icon", func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("url")
		if target == "" {
			http.Error(w, "missing ?url= query parameter", http.StatusBadRequest)
			return
		}
		res, err := client.Fetch(r.Context(), target)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", res.ContentType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("X-GetIcon-Source", res.SourceURL)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.Data)
	})

	mux.HandleFunc("/inspect", func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("url")
		if target == "" {
			http.Error(w, "missing ?url= query parameter", http.StatusBadRequest)
			return
		}
		candidates, err := client.Discover(r.Context(), target)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(candidates)
	})

	fmt.Printf("geticon server listening on http://localhost%s (GET /icon?url=github.com)\n", *addr)
	srv := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func extFromContentType(ct string) string {
	switch strings.ToLower(strings.Split(ct, ";")[0]) {
	case "image/svg+xml":
		return ".svg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/jpeg":
		return ".jpg"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return ".ico"
	default:
		return ".bin"
	}
}
