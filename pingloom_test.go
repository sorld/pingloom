package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIPv4(t *testing.T) {
	for _, s := range []string{"", "localhost", "[::1]", "127.0.0.1", "0.0.0.0", "255.255.255.255", "8.8.8.8:53", "169.254.1.1", "224.0.0.251", "::ffff:192.0.2.1"} {
		if validIP(s) {
			t.Fatal(s)
		}
	}
	if !validIP("192.0.2.2") {
		t.Fatal("IPv4")
	}
}
func TestProcessNames(t *testing.T) {
	for _, s := range []string{"", "test.exe,", "a*b.exe", "C:\\temp\\file.exe", "-force.exe", "a;echo.exe", "x'.exe", "*.exe", "a\nb.exe"} {
		if validExe(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"Game_1.exe", "cs2.exe", "Big Game (64).EXE", "Игра.exe"} {
		if !validExe(s) {
			t.Fatal(s)
		}
	}
}
func TestProfile(t *testing.T) {
	n := link{adapter{1, "A", "192.168.10.1", "192.168.10.254", false}, []adapter{{2, "B", "192.168.11.1", "192.168.11.254", false}}}
	for _, cfg := range []modeConfig{
		{}, {Game: "Foo.exe", Background: "FOO.EXE", Limit: 1}, {Background: "a.exe", Limit: 0},
		{Background: "a.exe", Limit: 1001}, {Target: controlA, Reserve: 2}, {Target: "127.0.0.1", Reserve: 2},
		{Target: "192.168.10.1", Reserve: 2}, {Target: "192.0.2.5", Reserve: 1}, {Target: "192.0.2.5", Reserve: 4},
	} {
		if _, err := cfg.validate(n); err == nil {
			t.Fatalf("invalid %+v", cfg)
		}
	}
	b, err := (modeConfig{Game: "Play.exe", Background: "Upload.exe", Limit: 2, Target: "192.0.2.7", Reserve: 2}).validate(n)
	if err != nil || b.Index != 2 {
		t.Fatal(b, err)
	}
}
func TestBackupAndRecovery(t *testing.T) {
	var f failover
	for range 8 {
		if f.step(false, true) {
			t.Fatal("no baseline")
		}
	}
	for range 3 {
		f.step(true, true)
	}
	for range 8 {
		if f.step(false, false) {
			t.Fatal("backup unavailable")
		}
	}
	for range 4 {
		if f.step(false, true) {
			t.Fatal("early")
		}
	}
	if !f.step(false, true) {
		t.Fatal("did not switch")
	}
	for range 19 {
		if !f.step(true, true) {
			t.Fatal("early restore")
		}
	}
	if f.step(true, true) {
		t.Fatal("did not restore")
	}
}
func TestNoFlapping(t *testing.T) {
	var f failover
	for range 20 {
		f.step(true, true)
		for range 3 {
			if f.step(false, true) {
				t.Fatal("unstable")
			}
		}
	}
}
func TestSessionControls(t *testing.T) {
	m := createMeter(true)
	if len(m.Points) != 240 || m.Online {
		t.Fatal("demo")
	}
	if err := m.control("target", "127.0.0.1"); err == nil || len(m.Points) != 240 {
		t.Fatal("bad target")
	}
	if err := m.control("target", "192.0.2.5"); err != nil || len(m.Points) != 0 {
		t.Fatal("reset")
	}
	m.control("pause", "")
	if !m.Paused {
		t.Fatal("pause")
	}
	m.control("reset", "")
	if m.Paused {
		t.Fatal("start")
	}
}
func TestBoundedHistory(t *testing.T) {
	m := createMeter(false)
	for i := 0; i < maxSamples+120; i++ {
		m.add(point{Time: int64(i) * 1000, Values: [4]int{i, 20, 30, -2}})
	}
	if len(m.Points) != maxSamples || m.Points[0].Values[0] != 120 {
		t.Fatal(len(m.Points))
	}
	var data state
	if err := json.Unmarshal(m.snapshot(0, modeStatus{}), &data); err != nil || len(data.Points) != 900 {
		t.Fatal(err)
	}
}
func TestCSV(t *testing.T) {
	m := createMeter(false)
	m.add(point{Time: 0, Values: [4]int{1, timeout, missing, 20}})
	var out bytes.Buffer
	m.export(&out)
	if !strings.Contains(out.String(), "1970-01-01T00:00:00Z;1;timeout;;20") {
		t.Fatal(out.String())
	}
}

func TestLoopbackAPI(t *testing.T) {
	p := panel{meter: createMeter(true), host: "127.0.0.1:10101", key: token()}
	handler := p.handler()
	for _, tc := range []struct {
		route, key, host, origin, body string
		code                           int
	}{
		{"/state", "", p.host, "", "", 403},
		{"/state", p.key, "localhost:10101", "", "", 403},
		{"/state", p.key, p.host, "https://other.invalid", "", 403},
		{"/bridge", p.key, p.host, "", "{}", 403},
		{"/state", p.key, p.host, "http://" + p.host, "", 200},
		{"/enable", p.key, p.host, "", "{}", 400},
		{"/action", p.key, p.host, "", "{\"action\":\"bogus\"}", 400},
		{"/csv", p.key, p.host, "", "", 200},
	} {
		r := httptest.NewRequest("POST", "http://"+tc.host+tc.route, strings.NewReader(tc.body))
		r.Header.Set("X-Pingloom", tc.key)
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.route, w.Code, tc.code)
		}
	}
	for _, path := range []string{"/", "/app.js", "/style.css", "/metrics.wasm", "/logo.svg", "/main.go"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+p.host+path, nil))
		if path == "/main.go" && w.Code != 404 {
			t.Fatal("source served")
		}
		if path != "/main.go" && (w.Code != 200 || w.Body.Len() == 0) {
			t.Fatal("missing asset", path)
		}
		if path == "/metrics.wasm" && w.Header().Get("Content-Type") != "application/wasm" {
			t.Fatal(path)
		}
	}
}
func TestWorkerLifecycle(t *testing.T) {
	c := controller{key: token(), updated: time.Now()}
	current := c.key
	if _, ok := c.exchange("other", signal{Phase: "active"}); ok {
		t.Fatal("wrong session")
	}
	if action, ok := c.exchange(current, signal{Phase: "active"}); !ok || !action.Run {
		t.Fatal()
	}
	c.stop()
	if action, ok := c.exchange(current, signal{Phase: "active"}); !ok || action.Run {
		t.Fatal()
	}
	c.exchange(current, signal{Phase: "off"})
	if _, ok := c.exchange(current, signal{Phase: "active"}); ok {
		t.Fatal("reused session")
	}
}

func TestRouteIdentity(t *testing.T) {
	for _, tc := range []struct {
		kind              uint32
		name, description string
		tunnel            bool
	}{
		{6, "client-tun", "", true}, {6, "Private", "Wintun Userspace Tunnel", true},
		{131, "Link", "", true}, {6, "tun0", "", true}, {6, "wg1", "", true}, {6, "Ethernet 2", "", false},
		{71, "Wi-Fi", "Intel", false}, {6, "Fortune", "Office", false},
	} {
		if looksLikeTunnel(tc.kind, tc.name, tc.description) != tc.tunnel {
			t.Fatal(tc.name)
		}
	}
}

func TestChangeOfRouteKeepsCSV(t *testing.T) {
	m := createMeter(true)
	m.Points = m.Points[:0]
	m.add(point{Time: 1, Values: [4]int{5, 19, 21, 30}})
	paths := m.Routes
	paths[0] = adapter{Index: 34, Name: "test-tun", Gateway: "192.0.2.1", Tunnel: true}
	paths[1] = paths[0]
	m.applyNetwork(link{Active: paths[0]}, paths)
	m.add(point{Time: time.Now().UnixMilli() + 1, Values: [4]int{0, 0, 24, 32}})
	var s state
	if e := json.Unmarshal(m.snapshot(0, modeStatus{}), &s); e != nil {
		t.Fatal(e)
	}
	if s.Points[0].Values != [4]int{-2, -2, 21, 30} || s.Points[len(s.Points)-1].Values != [4]int{0, 0, 24, 32} || !s.Network.Active.Tunnel {
		t.Fatal(s.Points)
	}
	var out bytes.Buffer
	m.export(&out)
	if !strings.Contains(out.String(), ";5;19;21;30;192.168.1.1") || !strings.Contains(out.String(), ";0;0;24;32;192.0.2.1") {
		t.Fatal(out.String())
	}
}
