package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWindowSurvivesThrottledTimers(t *testing.T) {
	p := panel{meter: createMeter(true), key: token(), done: make(chan struct{})}
	s := httptest.NewUnstartedServer(p.handler())
	p.host = s.Listener.Addr().String()
	s.Start()
	defer s.Close()
	defer close(p.done)
	client := s.Client()
	client.Timeout = 5 * time.Second
	req, _ := http.NewRequest("POST", s.URL+"/window", nil)
	denied, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != 403 || p.windows.Load() != 0 {
		t.Fatal("anonymous window")
	}
	req.Header.Set("X-Pingloom", p.key)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || line != ": pingloom\n" {
		t.Fatal(line, err)
	}
	now := time.Now().Unix()
	p.last.Store(now - 1500)
	if p.windows.Load() != 1 || p.shouldStop(now, now-1) {
		t.Fatal("idle but open")
	}
	res.Body.Close()
	limit := time.Now().Add(2 * time.Second)
	for p.windows.Load() > 0 && time.Now().Before(limit) {
		time.Sleep(time.Millisecond)
	}
	if p.windows.Load() != 0 || p.shouldStop(now+1, now) {
		t.Fatal("no reconnection grace period")
	}
}
func TestSleepReloadAndShutdown(t *testing.T) {
	p := panel{}
	p.last.Store(1000)
	if !p.shouldStop(1220, 1219) {
		t.Fatal("orphaned")
	}
	if p.shouldStop(1800, 1020) || p.shouldStop(1801, 1800) {
		t.Fatal("system wake")
	}
	p.closing.Store(1802)
	if p.shouldStop(1805, 1804) || !p.shouldStop(1808, 1807) {
		t.Fatal("grace period")
	}
	p.windows.Store(1)
	if p.shouldStop(1809, 1808) {
		t.Fatal("second tab")
	}
}
