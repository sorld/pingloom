package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed policy.ps1
var policy string

type modeConfig struct {
	Game       string
	Background string
	Limit      int
	Reserve    int
	Target     string
}
type modeStatus struct {
	Status, Message string
	Config          modeConfig
	Switched        bool
}
type bridge struct {
	Run    bool
	Config modeConfig
}
type signal struct {
	Phase, Detail string
	Switched      bool
}
type controller struct {
	sync.Mutex
	value   modeStatus
	key     string
	updated time.Time
}

func token() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

var filename = regexp.MustCompile("(?i)^[a-zа-я0-9_][a-zа-я0-9 ._()+-]{0,80}\\.exe$")

func validExe(s string) bool { return filename.MatchString(s) && !strings.Contains(s, "..") }

func (cfg modeConfig) validate(n link) (adapter, error) {
	var empty adapter
	if cfg.Game == "" && cfg.Background == "" && cfg.Reserve == 0 {
		return empty, errors.New("Выбери хотя бы одну функцию")
	}
	if cfg.Game != "" && !validExe(cfg.Game) {
		return empty, errors.New("Нужно имя игры с .exe без пути")
	}
	if cfg.Background != "" {
		if !validExe(cfg.Background) || strings.EqualFold(cfg.Game, cfg.Background) {
			return empty, errors.New("Выбери отдельную фоновую программу с .exe")
		}
		if cfg.Limit < 1 || cfg.Limit > 1000 {
			return empty, errors.New("Скорость от 1 до 1000 Мбит/с")
		}
	}
	if cfg.Reserve == 0 {
		return empty, nil
	}
	target, err := netip.ParseAddr(cfg.Target)
	if err != nil || !validIP(cfg.Target) || target.IsPrivate() || cfg.Target == controlA || cfg.Target == controlB || cfg.Target == n.Active.Gateway || cfg.Target == n.Active.IP {
		return empty, errors.New("Для резерва задай отдельный публичный IPv4 игрового сервера")
	}
	for _, a := range n.Others {
		if a.Index == cfg.Reserve && a.Index > 0 && a.Index != n.Active.Index && validIP(n.Active.IP) && validIP(a.IP) && validIP(a.Gateway) && a.IP != n.Active.IP && a.Gateway != cfg.Target && a.IP != cfg.Target {
			return a, nil
		}
	}
	return empty, errors.New("Резервный адаптер недоступен. Проверь второе подключение")
}

func (c *controller) status() modeStatus {
	c.Lock()
	defer c.Unlock()
	if c.key != "" && time.Since(c.updated) > 95*time.Second {
		c.key = ""
		c.value = modeStatus{Status: "error", Message: "Нет связи с модулем Windows. Если правила остались, перезагрузи ПК"}
	}
	return c.value
}

func (c *controller) start(cfg modeConfig, n link, port string) error {
	if _, err := cfg.validate(n); err != nil {
		return err
	}
	c.Lock()
	defer c.Unlock()
	if c.key != "" {
		return errors.New("Сначала заверши действующий режим")
	}
	key := token()
	c.key = key
	c.updated = time.Now()
	c.value = modeStatus{Status: "starting", Config: cfg, Message: "Ожидаем разрешения Windows"}
	go func() {
		if err := elevate(port, key); err != nil {
			c.Lock()
			defer c.Unlock()
			if c.key == key {
				c.key = ""
				c.value = modeStatus{Status: "error", Message: err.Error()}
			}
		}
	}()
	return nil
}

func (c *controller) stop() {
	c.Lock()
	defer c.Unlock()
	if c.key == "" {
		return
	}
	if c.value.Status == "starting" && c.value.Message == "Ожидаем разрешения Windows" {
		c.key = ""
		c.value = modeStatus{Status: "off"}
		return
	}
	c.value.Status = "stopping"
	c.value.Message = "Снимаем временные правила"
}

// Вторая учетная метка доступна только локальному помощнику и меняется при каждом запуске.
func (c *controller) exchange(key string, s signal) (bridge, bool) {
	c.Lock()
	defer c.Unlock()
	if key == "" || key != c.key {
		return bridge{}, false
	}
	c.updated = time.Now()
	switch s.Phase {
	case "off", "error":
		c.key = ""
		c.value = modeStatus{Status: s.Phase, Message: s.Detail}
		return bridge{}, true
	case "active", "starting":
		if c.value.Status != "stopping" {
			c.value.Status = s.Phase
			c.value.Message = s.Detail
			c.value.Switched = s.Switched
		}
	default:
		return bridge{}, false
	}
	return bridge{Run: c.value.Status != "stopping", Config: c.value.Config}, true
}

// Один бесшумный адрес не вызывает переключение. Ждем подтверждения обоих каналов.
type failover struct {
	trained, bad, good int
	switched           bool
}

func (f *failover) step(mainOK, backupOK bool) bool {
	if mainOK {
		f.bad = 0
		f.good++
		if f.trained < 3 {
			f.trained++
		}
	} else {
		f.good = 0
		if backupOK && f.trained >= 3 {
			f.bad++
		} else {
			f.bad = 0
		}
	}
	if !f.switched && f.bad >= 5 {
		f.switched = true
	}
	if f.switched && (f.good >= 20 || mainOK && !backupOK && f.good >= 3) {
		f.switched = false
	}
	return f.switched
}

func runRule(action, id string, cfg modeConfig, b adapter) error {
	env := []string{
		"PL_TASK=" + action, "PL_ID=" + id, "PL_GAME=" + cfg.Game, "PL_BACK=" + cfg.Background,
		"PL_RATE=" + strconv.Itoa(cfg.Limit), "PL_ADAPTER=" + strconv.Itoa(b.Index),
		"PL_HOP=" + b.Gateway, "PL_TARGET=" + cfg.Target,
	}
	return shell(policy, env)
}
func availability(primary, backup string) (bool, bool) {
	var probes [4]int
	var wg sync.WaitGroup
	for i, v := range [4]string{primary, primary, backup, backup} {
		wg.Add(1)
		go func() { defer wg.Done(); probes[i] = probe(v, [2]string{controlA, controlB}[i%2]) }()
	}
	wg.Wait()
	return probes[0] >= 0 || probes[1] >= 0, probes[2] >= 0 || probes[3] >= 0
}

// Помощник получает параметры только один раз. При потере связи снимает свои правила.
func helper(port, key string) error {
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 || len(key) != 48 {
		return errors.New("Недопустимый вызов помощника")
	}
	if _, err = hex.DecodeString(key); err != nil {
		return err
	}
	client := http.Client{Timeout: 1800 * time.Millisecond, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	exchange := func(s signal) (bridge, error) {
		var b bridge
		body, _ := json.Marshal(s)
		req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/bridge", number), bytes.NewReader(body))
		if err != nil {
			return b, err
		}
		req.Header.Set("X-Worker", key)
		resp, err := client.Do(req)
		if err != nil {
			return b, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return b, errors.New("Сеанс завершен")
		}
		err = json.NewDecoder(resp.Body).Decode(&b)
		return b, err
	}
	first, err := exchange(signal{Phase: "starting", Detail: "Проверяем настройки Windows"})
	if err != nil || !first.Run {
		return err
	}
	cfg := first.Config
	netState := readNetwork()
	backup, err := cfg.validate(netState)
	if err != nil {
		exchange(signal{Phase: "error", Detail: err.Error()})
		return err
	}
	if cfg.Reserve == 0 {
		cfg.Target = ""
	}
	id := "Pingloom-" + token()[:18]
	if err = runRule("begin", id, cfg, backup); err != nil {
		exchange(signal{Phase: "error", Detail: err.Error()})
		return err
	}
	defer client.CloseIdleConnections()
	var state failover
	installed := false
	reason := ""
	message := "Правила активны"
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		current, e := exchange(signal{Phase: "active", Detail: message, Switched: installed})
		if e != nil || !current.Run {
			break
		}
		if backup.Index > 0 {
			ok, reserve := availability(netState.Active.IP, backup.IP)
			use := state.step(ok, reserve)
			if use != installed {
				action := "restore"
				if use {
					action = "switch"
				}
				if e = runRule(action, id, cfg, backup); e != nil {
					reason = e.Error()
					break
				}
				installed = use
			}
			switch {
			case installed:
				message = "Адрес игры на резервном подключении"
			case !reserve:
				message = "Резерв не отвечает на контрольные запросы"
			case state.trained < 3:
				message = "Проверяем основной канал"
			default:
				message = "Основной канал активен, резерв готов"
			}
		}
		<-ticker.C
	}
	if installed {
		if e := runRule("restore", id, cfg, backup); e != nil {
			reason += " Не удалось снять маршрут. " + e.Error()
		}
	}
	if e := runRule("end", id, cfg, backup); e != nil {
		reason += " Не удалось снять QoS. " + e.Error()
	}
	if reason != "" {
		exchange(signal{Phase: "error", Detail: reason})
		return errors.New(reason)
	}
	exchange(signal{Phase: "off"})
	return nil
}
