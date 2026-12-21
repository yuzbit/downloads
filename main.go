// Command downloads is a download manager meant to sit inside YesNAS as an embedded app.
// It drives aria2 for links, magnets and .torrent files, signs people in with YesNAS's single sign-on,
// asks YesNAS whether a user may write to a folder, and searches the Torznab sources an admin adds.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

//go:embed all:web/dist
var webFiles embed.FS

// Config comes from the environment; see compose.yaml
type Config struct {
	Addr     string // where this server listens, on this machine only
	Host     string // YesNAS on this machine, for sign-in and folder permissions
	AppID    string // the app's ID in YesNAS, the /apps/<id>/ part
	Client   string // single sign-on client ID
	Secret   string // single sign-on client secret
	Token    string // YesNAS import token, lets this app ask about a user's folders
	Data     string // the app's own files: tasks, sources, aria2 session
	Mounts   []mount
	RPCPort  string
	PeerPort string
	IPv6     bool // the machine has a public IPv6 address, so DHT runs over IPv6 too
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	cfg := Config{
		Addr:     env("DL_ADDR", "127.0.0.1:18090"),
		Host:     env("DL_HOST_URL", "http://127.0.0.1:8088"),
		AppID:    env("DL_APP_ID", "downloads"),
		Client:   os.Getenv("DL_CLIENT_ID"),
		Secret:   os.Getenv("DL_CLIENT_SECRET"),
		Token:    os.Getenv("DL_IMPORT_TOKEN"),
		Data:     env("DL_DATA", "/config"),
		Mounts:   parseMounts(env("DL_HOST_MOUNTS", "/mnt:/host/mnt,/data:/host/data")),
		RPCPort:  env("DL_RPC_PORT", "16800"),
		PeerPort: env("DL_PEER_PORT", "6881"),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(cfg.Data, 0o700); err != nil {
		slog.Error("data folder", "err", err)
		os.Exit(1)
	}
	cfg.IPv6 = globalIPv6()
	center := newCenter(cfg.Data)
	reports := newReporter(center)
	aria, err := startAria(ctx, cfg)
	if err != nil {
		slog.Error("starting aria2", "err", err)
		reports.add("starting aria2: "+err.Error(), "", "", 0, true)
		os.Exit(1)
	}
	app, err := newApp(cfg, aria)
	if err != nil {
		slog.Error("loading", "err", err)
		os.Exit(1)
	}
	app.center = center
	go center.run(ctx)
	app.startSpeed(ctx)
	go app.watch(ctx)
	go app.recheck(ctx)
	go app.keepPort(ctx)
	app.linkBundled(ctx)

	dist, _ := fs.Sub(webFiles, "web/dist")
	mux := http.NewServeMux()
	app.routes(mux)
	mux.Handle("GET /", page(dist))

	srv := &http.Server{Addr: cfg.Addr, Handler: reports.watch(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	slog.Info("listening", "addr", cfg.Addr, "version", version)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
	aria.wait()
	app.waitPort()
}

// page serves the web page; every address that isn't a file gets index.html
func page(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(dist, trimSlash(r.URL.Path)); err != nil || r.URL.Path == "/" {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, dist, "index.html")
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}

func trimSlash(p string) string {
	for len(p) > 0 && p[0] == '/' {
		p = p[1:]
	}
	if p == "" {
		return "."
	}
	return p
}
