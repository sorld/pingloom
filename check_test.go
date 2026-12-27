package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifiedHandshake(t *testing.T) {
	var requests atomic.Int64
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cfg := &tls.Config{ServerName: "127.0.0.1", RootCAs: roots, MinVersion: tls.VersionTLS12}
	if elapsed, err := handshake(ctx, s.Listener.Addr().String(), cfg); err != nil || elapsed <= 0 {
		t.Fatal(elapsed, err)
	}
	other := cfg.Clone()
	other.ServerName = "other.invalid"
	if _, err := handshake(ctx, s.Listener.Addr().String(), other); err == nil {
		t.Fatal("wrong name accepted")
	}
	if requests.Load() != 0 {
		t.Fatal("unexpected application data")
	}
}

func TestCheckEndpoints(t *testing.T) {
	for i, want := range []string{"", controlA, controlB, ""} {
		if ip, _ := checkDestination(i); ip != want {
			t.Fatal(i, ip)
		}
	}
	p := panel{meter: createMeter(true), host: "127.0.0.1:5000", key: token()}
	handler := p.handler()
	for _, tc := range []struct {
		body string
		demo bool
		key  string
		code int
	}{
		{`{"Node":1}`, false, "", 403},
		{`{"Node":1}`, true, p.key, 400},
		{`{"Node":3}`, false, p.key, 400},
		{`{"Node":1,"Address":"127.0.0.1"}`, false, p.key, 400},
	} {
		p.meter.Demo = tc.demo
		req := httptest.NewRequest(http.MethodPost, "http://"+p.host+"/check", strings.NewReader(tc.body))
		req.Header.Set("X-Pingloom", tc.key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code)
		}
		if tc.code == 400 && !json.Valid(w.Body.Bytes()) {
			t.Fatal(w.Body.String())
		}
	}
	p.checking.Store(true)
	if _, err := p.checkTLS(context.Background(), 2); err == nil {
		t.Fatal("duplicate check")
	}
}
