package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The BT port: peers on the internet can only connect to this NAS when the router passes the port on. This app asks
// the router to do that over UPnP, keeps the mapping alive while it runs and takes it away when it stops. Without
// inbound connections downloads still work, but with fewer peers; rare torrents may not start at all.

// portState is what the page shows about the BT port
type portState struct {
	Port   string `json:"port"`
	Map    string `json:"map"` // "mapped", "none" (no UPnP router found), "cgnat" (the router has no public address), "failed" or "" (still trying)
	Router string `json:"router,omitempty"`
	Public string `json:"public,omitempty"` // the router's internet address
	Local  string `json:"local,omitempty"`  // this NAS's address on the router's network
	Err    string `json:"err,omitempty"`
	IPv6   bool   `json:"ipv6"` // DHT runs over IPv6 too
	Check  *struct {
		OK bool  `json:"ok"`
		At int64 `json:"at"`
	} `json:"check,omitempty"`
}

type ports struct {
	mu   sync.Mutex
	st   portState
	done chan struct{} // closed once the mapping is taken away at shutdown
}

// igd is the router's port mapping service
type igd struct {
	control, service string
	local            string
}

const ssdpWait = 3 * time.Second

// findIGD asks the network for an internet gateway and its port mapping service
func findIGD(ctx context.Context) (*igd, error) {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for _, st := range []string{"urn:schemas-upnp-org:device:InternetGatewayDevice:2", "urn:schemas-upnp-org:device:InternetGatewayDevice:1"} {
		msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + st + "\r\n\r\n"
		if _, err := conn.WriteTo([]byte(msg), dst); err != nil {
			return nil, err
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(ssdpWait))
	buf := make([]byte, 4096)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return nil, errors.New("no UPnP router answered")
		}
		var loc string
		for _, l := range strings.Split(string(buf[:n]), "\r\n") {
			if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "location") {
				loc = strings.TrimSpace(v)
			}
		}
		if loc == "" {
			continue
		}
		if g, err := describe(ctx, loc); err == nil {
			return g, nil
		}
	}
}

// describe reads the router's description for its WAN connection service
func describe(ctx context.Context, loc string) (*igd, error) {
	base, err := url.Parse(loc)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, errors.New("bad location")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
	if err != nil {
		return nil, err
	}
	res, err := upnpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var doc struct {
		URLBase  string `xml:"URLBase"`
		Services []struct {
			Type    string `xml:"serviceType"`
			Control string `xml:"controlURL"`
		} `xml:"device>deviceList>device>deviceList>device>serviceList>service"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	if doc.URLBase != "" {
		if b, err := url.Parse(doc.URLBase); err == nil {
			base = b
		}
	}
	// which address of this NAS the router sees
	c, err := net.Dial("udp4", base.Host)
	if err != nil {
		return nil, err
	}
	local := c.LocalAddr().(*net.UDPAddr).IP.String()
	c.Close()
	for _, want := range []string{"WANIPConnection", "WANPPPConnection"} {
		for _, s := range doc.Services {
			if strings.Contains(s.Type, want) {
				ctl, err := base.Parse(s.Control)
				if err != nil {
					return nil, err
				}
				return &igd{control: ctl.String(), service: s.Type, local: local}, nil
			}
		}
	}
	return nil, errors.New("the router has no port mapping service")
}

var upnpClient = &http.Client{Timeout: 10 * time.Second}

// soap calls one action of the router's service and returns its answer's fields
func (g *igd) soap(ctx context.Context, action string, args [][2]string) (map[string]string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	fmt.Fprintf(&b, `<u:%s xmlns:u="%s">`, action, g.service)
	for _, a := range args {
		b.WriteString("<" + a[0] + ">")
		_ = xml.EscapeText(&b, []byte(a[1]))
		b.WriteString("</" + a[0] + ">")
	}
	fmt.Fprintf(&b, `</u:%s></s:Body></s:Envelope>`, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.control, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+g.service+"#"+action+`"`)
	res, err := upnpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	// read every leaf element: the answer's fields, or the error's code and description
	out := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(body))
	var name string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
		case xml.CharData:
			if name != "" && strings.TrimSpace(string(t)) != "" {
				out[name] = strings.TrimSpace(string(t))
			}
		case xml.EndElement:
			name = ""
		}
	}
	if res.StatusCode != http.StatusOK {
		if d := out["errorDescription"]; d != "" {
			return out, fmt.Errorf("%s (%s)", d, out["errorCode"])
		}
		return out, errors.New(res.Status)
	}
	return out, nil
}

func (g *igd) add(ctx context.Context, proto, port string) error {
	args := func(lease string) [][2]string {
		return [][2]string{
			{"NewRemoteHost", ""}, {"NewExternalPort", port}, {"NewProtocol", proto}, {"NewInternalPort", port},
			{"NewInternalClient", g.local}, {"NewEnabled", "1"}, {"NewPortMappingDescription", "YesNAS downloads BT"},
			{"NewLeaseDuration", lease},
		}
	}
	out, err := g.soap(ctx, "AddPortMapping", args("3600"))
	if err != nil && out["errorCode"] == "725" { // the router only takes mappings without an end; they're taken away at shutdown
		_, err = g.soap(ctx, "AddPortMapping", args("0"))
	}
	return err
}

func (g *igd) remove(ctx context.Context, proto, port string) {
	_, _ = g.soap(ctx, "DeletePortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", port}, {"NewProtocol", proto}})
}

// globalIPv6 tells whether this machine has an IPv6 address the internet can reach
func globalIPv6() bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, x := range addrs {
		if n, ok := x.(*net.IPNet); ok && n.IP.To4() == nil && n.IP.IsGlobalUnicast() && !n.IP.IsPrivate() {
			return true
		}
	}
	return false
}

// private tells an address the internet can't reach, such as the carrier's shared one
func private(s string) bool {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return true
	}
	return a.IsPrivate() || a.IsLoopback() || a.IsUnspecified() || netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}

// keepPort maps the BT port on the router now and every 20 minutes, and takes the mapping away when ctx ends
func (a *App) keepPort(ctx context.Context) {
	port := a.cfg.PeerPort
	a.ports.mu.Lock()
	a.ports.st.Port, a.ports.st.IPv6 = port, a.cfg.IPv6
	a.ports.done = make(chan struct{})
	a.ports.mu.Unlock()
	var g *igd
	defer func() {
		if g != nil {
			c, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			g.remove(c, "TCP", port)
			g.remove(c, "UDP", port)
			cancel()
		}
		close(a.ports.done)
	}()
	for {
		st := portState{}
		found, err := findIGD(ctx)
		switch {
		case err != nil:
			st.Map, g = "none", nil
		default:
			g = found
			st.Local = g.local
			if c, err := url.Parse(g.control); err == nil {
				st.Router = c.Hostname()
			}
			if out, err := g.soap(ctx, "GetExternalIPAddress", nil); err == nil {
				st.Public = out["NewExternalIPAddress"]
			}
			err = g.add(ctx, "TCP", port)
			if err == nil {
				err = g.add(ctx, "UDP", port)
			}
			switch {
			case err != nil:
				st.Map, st.Err = "failed", err.Error()
			case st.Public != "" && private(st.Public):
				st.Map = "cgnat"
			default:
				st.Map = "mapped"
			}
		}
		a.ports.mu.Lock()
		st.Port, st.IPv6, st.Check = port, a.cfg.IPv6, a.ports.st.Check
		a.ports.st = st
		a.ports.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Minute):
		}
	}
}

// waitPort waits a little for the mapping to be taken away at shutdown
func (a *App) waitPort() {
	if a.ports.done == nil {
		return
	}
	select {
	case <-a.ports.done:
	case <-time.After(6 * time.Second):
	}
}

func (a *App) portInfo(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change settings")
		return
	}
	a.ports.mu.Lock()
	st := a.ports.st
	a.ports.mu.Unlock()
	reply(w, st)
}

// checkPort asks a public port checker, the one Transmission uses, to connect to the BT port from the internet. It
// learns this NAS's internet address from the request, so it only runs when an admin asks.
func (a *App) checkPort(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change settings")
		return
	}
	if _, err := strconv.Atoi(a.cfg.PeerPort); err != nil {
		fail(w, http.StatusInternalServerError, "Invalid port")
		return
	}
	// aria2 only listens on the port while a BT download runs; when it doesn't, answer here for the check, so it tells
	// whether the router and firewall let the internet in
	if ln, err := net.Listen("tcp", ":"+a.cfg.PeerPort); err == nil {
		defer ln.Close()
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://portcheck.transmissionbt.com/"+a.cfg.PeerPort, nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := upnpClient.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway, "Couldn't reach the port checker")
		return
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64))
	ans := strings.TrimSpace(string(b))
	if res.StatusCode != http.StatusOK || (ans != "1" && ans != "0") {
		fail(w, http.StatusBadGateway, "Couldn't reach the port checker")
		return
	}
	a.ports.mu.Lock()
	a.ports.st.Check = &struct {
		OK bool  `json:"ok"`
		At int64 `json:"at"`
	}{ans == "1", time.Now().Unix()}
	st := a.ports.st
	a.ports.mu.Unlock()
	reply(w, st)
}
