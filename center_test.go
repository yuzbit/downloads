package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

func TestBuildOf(t *testing.T) {
	for v, want := range map[string]int{"0.1.0": 1000, "v1.2.3": 1_002_003, "dev": 0, "1.2": 0} {
		if got := buildOf(v); got != want {
			t.Errorf("buildOf(%q) = %d, want %d", v, got, want)
		}
	}
}

func TestVerify(t *testing.T) {
	text := `{"app":"download","version":"0.2.0","build":2000,"minBuild":1001}`
	key, _ := base64.StdEncoding.DecodeString(centerKey)
	// The real private key is not here: a good signature can't be made, so check that made-up ones fail
	if _, ok := verify(text, base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))); ok {
		t.Fatal("a zero signature passed")
	}
	if len(key) != ed25519.PublicKeySize {
		t.Fatal("bad built-in key")
	}
}

func TestStatus(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "0.1.0"
	c := &center{latest: "0.2.0", minimum: 1001}
	s := c.status()
	if s["update"] != "0.2.0" || s["required"] != true {
		t.Fatalf("status = %v", s)
	}
	version = "dev"
	if _, ok := c.status()["update"]; ok {
		t.Fatal("a dev build was offered an update")
	}
}
