package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	ossignal "os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed ui/*
var assets embed.FS

type panel struct {
	meter           *meter
	mode            controller
	host, key, port string
	last            atomic.Int64
	closing         atomic.Int64
	windows         atomic.Int64
	checking        atomic.Bool
	done            chan struct{}
}

func (p *panel) handler() http.Handler {
	web, _ := fs.Sub(assets, "ui")
	static := http.FileServer(http.FS(web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != p.host {
			http.Error(w, "Invalid host", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
		if r.Method == "GET" {
			switch r.URL.Path {
			case "/", "/app.js", "/style.css", "/metrics.wasm", "/logo.svg":
				if r.URL.Path == "/metrics.wasm" {
					w.Header().Set("Content-Type", "application/wasm")
				}
				static.ServeHTTP(w, r)
			default:
				http.NotFound(w, r)
			}
			return
		}
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+p.host {
			http.Error(w, "Origin denied", 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		reject := func(msg string) { w.WriteHeader(400); send(map[string]string{"error": msg}) }
		if r.URL.Path == "/bridge" {
			var data signal
			if decoder.Decode(&data) != nil {
				reject("Invalid message")
				return
			}
			x, ok := p.mode.exchange(r.Header.Get("X-Worker"), data)
			if !ok {
				http.Error(w, "Worker denied", 403)
				return
			}
			send(x)
			return
		}
		if p.key == "" || r.Header.Get("X-Pingloom") != p.key {
			http.Error(w, "Forbidden", 403)
			return
		}
		p.last.Store(time.Now().Unix())
		switch r.URL.Path {
		case "/window":
			p.watchWindow(w, r)
		case "/state":
			p.closing.Store(0)
			seconds, _ := strconv.Atoi(r.URL.Query().Get("seconds"))
			if seconds != 60 && seconds != 300 {
				seconds = 900
			}
			// При паузе окно остается привязано к последней пробе.
			p.meter.Lock()
			last := time.Now().UnixMilli()
			if n := len(p.meter.Points); n > 0 {
				last = p.meter.Points[n-1].Time
			}
			p.meter.Unlock()
			_, _ = w.Write(p.meter.snapshot(last-int64(seconds)*1000+1, p.mode.status()))
		case "/action":
			var cmd struct{ Action, Value string }
			if decoder.Decode(&cmd) != nil {
				reject("Неверная команда")
				return
			}
			status := p.mode.status()
			if cmd.Action == "target" && status.Config.Reserve != 0 {
				reject("Сначала отключи резервное подключение")
				return
			}
			if err := p.meter.control(cmd.Action, cmd.Value); err != nil {
				reject(err.Error())
				return
			}
			send(true)
		case "/check":
			var cmd struct{ Node int }
			if decoder.Decode(&cmd) != nil {
				reject("Некорректный узел")
				return
			}
			elapsed, err := p.checkTLS(r.Context(), cmd.Node)
			if err != nil {
				reject(err.Error())
				return
			}
			send(map[string]int64{"ms": elapsed})
		case "/processes":
			if p.meter.Demo {
				send([]string{})
				return
			}
			send(executables())
		case "/enable":
			if !windowsHost || p.meter.Demo {
				reject("В демонстрации Windows не меняется")
				return
			}
			var cfg modeConfig
			if decoder.Decode(&cfg) != nil {
				reject("Некорректные параметры")
				return
			}
			p.meter.Lock()
			cfg.Target = p.meter.Nodes[3]
			n := p.meter.Network
			p.meter.Unlock()
			if err := p.mode.start(cfg, n, p.port); err != nil {
				reject(err.Error())
				return
			}
			send(true)
		case "/disable":
			p.mode.stop()
			send(true)
		case "/csv":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", "attachment; filename=pingloom.csv")
			p.meter.export(w)
		case "/leave":
			p.closing.Store(time.Now().Unix())
			send(true)
		default:
			http.NotFound(w, r)
		}
	})
}

func (p *panel) serve(listener net.Listener, stop <-chan os.Signal) error {
	p.done = make(chan struct{})
	go p.meter.run(p.done)
	server := &http.Server{Handler: p.handler(), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 7 * time.Second, WriteTimeout: 12 * time.Second, MaxHeaderBytes: 16384}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	clock := time.NewTicker(time.Second)
	defer clock.Stop()
	previous := time.Now().Unix()
	p.last.Store(previous)
loop:
	for {
		select {
		case err := <-failed:
			close(p.done)
			p.mode.stop()
			return err
		case <-stop:
			break loop
		case t := <-clock.C:
			if p.shouldStop(t.Unix(), previous) {
				break loop
			}
			previous = t.Unix()
		}
	}
	close(p.done)
	p.mode.stop()
	// Оставляем локальную связь до подтверждения отката. При потере связи помощник
	// независимо завершает цикл и снимает созданные им правила.
	for i := 0; i < 80 && p.mode.status().Status == "stopping"; i++ {
		time.Sleep(150 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return server.Shutdown(ctx)
}

func launch(demo, noOpen bool) error {
	if !windowsHost && !demo {
		return errors.New("Для проверки интерфейса вне Windows запусти Pingloom -demo -no-open")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	host := l.Addr().String()
	p := &panel{meter: createMeter(demo), host: host, port: strings.Split(host, ":")[1], key: token()}
	url := "http://" + host + "/#" + p.key
	if noOpen {
		fmt.Println(url)
	} else if err := openPanel(url); err != nil {
		return err
	}
	stop := make(chan os.Signal, 1)
	ossignal.Notify(stop, os.Interrupt)
	defer ossignal.Stop(stop)
	return p.serve(l, stop)
}

func main() {
	if len(os.Args) == 4 && os.Args[1] == "-helper" {
		_ = helper(os.Args[2], os.Args[3])
		return
	}
	demo := flag.Bool("demo", false, "Показать искусственный сеанс без сетевых измерений")
	noOpen := flag.Bool("no-open", false, "Вывести локальную ссылку без запуска окна")
	flag.Parse()
	if err := launch(*demo, *noOpen); err != nil {
		showError(err.Error())
		os.Exit(1)
	}
}
