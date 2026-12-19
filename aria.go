package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"
)

// Aria runs aria2 and talks to it over JSON-RPC on this machine only, with a secret made new at every start
type Aria struct {
	url    string
	secret string
	done   chan struct{}
	seq    atomic.Int64
	client *http.Client
}

func startAria(ctx context.Context, cfg Config) (*Aria, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	a := &Aria{url: "http://127.0.0.1:" + cfg.RPCPort + "/jsonrpc", secret: hex.EncodeToString(b), done: make(chan struct{}), client: &http.Client{Timeout: 15 * time.Second}}
	session := filepath.Join(cfg.Data, "aria2.session")
	if _, err := os.Stat(session); err != nil {
		if err := os.WriteFile(session, nil, 0o600); err != nil {
			return nil, err
		}
	}
	tmp := filepath.Join(cfg.Data, "incoming")
	_ = os.MkdirAll(tmp, 0o700)
	args := []string{
		"--enable-rpc", "--rpc-listen-all=false", "--rpc-listen-port=" + cfg.RPCPort,
		"--rpc-max-request-size=16M",
		"--input-file=" + session, "--save-session=" + session, "--save-session-interval=20", "--force-save=false",
		"--dir=" + tmp, "--continue=true", "--max-concurrent-downloads=5",
		"--max-connection-per-server=8", "--split=8", "--min-split-size=4M",
		"--listen-port=" + cfg.PeerPort, "--dht-listen-port=" + cfg.PeerPort, "--enable-dht=true", "--enable-peer-exchange=true",
		// the DHT's known nodes are kept with the app's files, so it doesn't start from nothing after a restart
		"--dht-file-path=" + filepath.Join(cfg.Data, "dht.dat"), "--dht-entry-point=dht.transmissionbt.com:6881",
		"--bt-save-metadata=true", "--bt-load-saved-metadata=true", "--follow-torrent=mem",
		"--seed-ratio=1.0", "--seed-time=30",
		"--file-allocation=falloc", "--auto-file-renaming=true", "--allow-overwrite=false",
		"--console-log-level=warn", "--summary-interval=0", "--quiet=true",
	}
	if cfg.IPv6 {
		args = append(args, "--enable-dht6=true", "--dht-file-path6="+filepath.Join(cfg.Data, "dht6.dat"), "--dht-entry-point6=dht.transmissionbt.com:6881")
	}
	cmd := exec.CommandContext(ctx, "aria2c", append(args, "--rpc-secret="+a.secret)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) } // let it save the session
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = cmd.Wait(); close(a.done) }()
	for range 50 {
		if _, err := a.call(ctx, "aria2.getVersion"); err == nil {
			return a, nil
		}
		select {
		case <-a.done:
			return nil, errors.New("aria2 stopped right after starting")
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil, errors.New("aria2 didn't answer")
}

func (a *Aria) wait() { <-a.done }

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcErr) Error() string { return fmt.Sprintf("aria2: %s", e.Message) }

// call runs one method; the secret goes first, as aria2 wants
func (a *Aria) call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": a.seq.Add(1), "method": method, "params": append([]any{"token:" + a.secret}, params...)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcErr         `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Error != nil {
		return nil, out.Error
	}
	return out.Result, nil
}

// into runs a method and decodes its result
func (a *Aria) into(ctx context.Context, v any, method string, params ...any) error {
	raw, err := a.call(ctx, method, params...)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// File is one file of a download and the links it comes from
type File struct {
	Path string `json:"path"`
	URIs []URI  `json:"uris"`
}

type URI struct {
	URI string `json:"uri"`
}

// Status is what aria2 says about one download
type Status struct {
	GID             string   `json:"gid"`
	Status          string   `json:"status"` // active waiting paused error complete removed
	TotalLength     string   `json:"totalLength"`
	CompletedLength string   `json:"completedLength"`
	DownloadSpeed   string   `json:"downloadSpeed"`
	UploadSpeed     string   `json:"uploadSpeed"`
	Connections     string   `json:"connections"`
	NumSeeders      string   `json:"numSeeders"`
	Seeder          string   `json:"seeder"`
	ErrorCode       string   `json:"errorCode"`
	ErrorMessage    string   `json:"errorMessage"`
	Dir             string   `json:"dir"`
	InfoHash        string   `json:"infoHash"`
	FollowedBy      []string `json:"followedBy"`
	Following       string   `json:"following"`
	Files           []File   `json:"files"`
	Bittorrent      *struct {
		Info *struct {
			Name string `json:"name"`
		} `json:"info"`
	} `json:"bittorrent"`
}

var statusKeys = []string{"gid", "status", "totalLength", "completedLength", "downloadSpeed", "uploadSpeed", "connections", "numSeeders", "seeder", "errorCode", "errorMessage", "dir", "infoHash", "followedBy", "following", "files", "bittorrent"}

// all lists every download aria2 knows
func (a *Aria) all(ctx context.Context) ([]Status, error) {
	var act, wait, stop []Status
	if err := a.into(ctx, &act, "aria2.tellActive", statusKeys); err != nil {
		return nil, err
	}
	if err := a.into(ctx, &wait, "aria2.tellWaiting", 0, 1000, statusKeys); err != nil {
		return nil, err
	}
	if err := a.into(ctx, &stop, "aria2.tellStopped", 0, 1000, statusKeys); err != nil {
		return nil, err
	}
	return append(append(act, wait...), stop...), nil
}
