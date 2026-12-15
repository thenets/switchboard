// Command tts-preview exercises the same streaming service as voice calls.
// Only available on IPv4 loopback, independent of the paired host's state.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"switchboard/internal/tts"
)

//go:embed index.html
var page []byte

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	dir := flag.String("dir", filepath.Join(home, ".local", "share", "switchboard-tts"), "installed voice runtimes")
	port := flag.Int("port", 8766, "loopback port")
	flag.Parse()
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	host := ln.Addr().String()
	mux := http.NewServeMux()
	var names []string
	for _, name := range []string{"pocket", "qwen"} {
		path := filepath.Join(*dir, name, "run")
		if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0111 == 0 {
			continue
		}
		svc := tts.New(path)
		defer svc.Close()
		names = append(names, name)
		mux.Handle("POST /tts/"+name, svc)
	}
	if len(names) == 0 {
		log.Fatal("Install a voice first with tools/tts/install pocket")
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("GET /voices", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(names)
	})
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.Host != host || (r.Method == "POST" && (r.Header.Get("Origin") != "http://"+host || r.Header.Get("Content-Type") != "application/json")) {
			http.Error(w, "Local requests only", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); srv.Close() }()
	fmt.Println("Voice preview at http://" + host)
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Print(err)
	}
}
