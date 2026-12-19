package main

import (
	"path"
	"strings"
)

// mount is a host folder and where it appears inside the container
type mount struct{ host, inside string }

func parseMounts(s string) []mount {
	var out []mount
	for _, part := range strings.Split(s, ",") {
		h, in, ok := strings.Cut(strings.TrimSpace(part), ":")
		if ok && h != "" && in != "" {
			out = append(out, mount{path.Clean(h), path.Clean(in)})
		}
	}
	return out
}

// inside turns a host path (what people see in YesNAS) into the same place in the container; ok is false outside the mounts
func (c Config) inside(p string) (string, bool) {
	p = path.Clean("/" + p)
	for _, m := range c.Mounts {
		if p == m.host || strings.HasPrefix(p, m.host+"/") {
			return m.inside + strings.TrimPrefix(p, m.host), true
		}
	}
	return "", false
}

// outside turns a container path back into the host path
func (c Config) outside(p string) string {
	p = path.Clean(p)
	for _, m := range c.Mounts {
		if p == m.inside || strings.HasPrefix(p, m.inside+"/") {
			return m.host + strings.TrimPrefix(p, m.inside)
		}
	}
	return p
}
