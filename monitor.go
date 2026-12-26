package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

const timeout = -1
const missing = -2
const maxSamples = 21600
const controlA = "1.1.1.1"
const controlB = "8.8.8.8"

type adapter struct {
	Index             int
	Name, IP, Gateway string
}
type link struct {
	Active adapter
	Others []adapter
}
type event struct {
	Time       int64
	Type, Text string
}
type point struct {
	Time   int64
	Values [4]int
}
type state struct {
	Online  bool
	Paused  bool
	Demo    bool
	Start   int64
	Nodes   [4]string
	Network link
	Logs    []event
	Points  []point
	Mode    modeStatus
	Count   int
}
type meter struct {
	sync.Mutex
	state
	generation uint64
	rng        *rand.Rand
	tick       int
}

func validIP(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is4() && addr.IsGlobalUnicast() && !addr.IsLoopback() && addr.As4()[0] != 0
}

func (m *meter) log(kind, text string) {
	m.Logs = append(m.Logs, event{time.Now().UnixMilli(), kind, text})
	if len(m.Logs) > 240 {
		m.Logs = m.Logs[len(m.Logs)-240:]
	}
}

func createMeter(demo bool) *meter {
	m := &meter{rng: rand.New(rand.NewSource(42))}
	m.Demo = demo
	m.Network = readNetwork()
	m.Online = windowsHost && !demo
	m.Nodes = [4]string{m.Network.Active.Gateway, controlA, controlB, ""}
	m.reset()
	if demo {
		m.Network = link{Active: adapter{1, "Ethernet", "192.168.1.4", "192.168.1.1"}, Others: []adapter{{2, "Wi-Fi", "192.168.2.3", "192.168.2.1"}}}
		m.Nodes = [4]string{"192.168.1.1", controlA, controlB, "203.0.113.8"}
		m.Start = time.Now().Add(-239 * time.Second).UnixMilli()
		m.Logs[0].Time = m.Start
		for i := 0; i < 240; i++ {
			m.add(point{m.Start + int64(i)*1000, m.example()})
		}
	}
	return m
}

func (m *meter) reset() {
	m.generation++
	m.Start = time.Now().UnixMilli()
	m.Points = nil
	m.Count = 0
	m.Logs = nil
	m.log("start", "Сеанс запущен")
}

func (m *meter) setTarget(ip string) error {
	if ip != "" && (!validIP(ip) || ip == controlA || ip == controlB || ip == m.Nodes[0]) {
		return errors.New("Укажи отдельный IPv4 сервера без порта")
	}
	if m.Nodes[3] != ip {
		m.Nodes[3] = ip
		m.reset()
	}
	return nil
}

// Искусственные значения выдаются исключительно при явном флаге -demo.
func (m *meter) example() (v [4]int) {
	i := m.tick
	m.tick++
	base := 19 + m.rng.Intn(5)
	v = [4]int{1 + m.rng.Intn(2), base, base + 6 + m.rng.Intn(3), base + 17 + m.rng.Intn(4)}
	if i%60 == 14 || i%60 == 15 || i%60 == 16 {
		v[1] += []int{14, 42, 19}[i%60-14]
		v[2] += 18
		v[3] += 33
	}
	if i%60 == 39 {
		v[1] = timeout
	}
	if i%60 == 45 {
		v[3] += 27
		v[1] += 9
	}
	if m.Nodes[3] == "" {
		v[3] = missing
	}
	return
}

func (m *meter) add(p point) {
	if len(m.Points) >= maxSamples {
		m.Points = m.Points[1:]
	}
	if len(m.Points) > 0 && p.Time-m.Points[len(m.Points)-1].Time > 2300 {
		m.Points = append(m.Points, point{p.Time - 1000, [4]int{missing, missing, missing, missing}})
	}
	m.Points = append(m.Points, p)
	if len(m.Points) > maxSamples {
		m.Points = m.Points[len(m.Points)-maxSamples:]
	}
	m.Count++
}

// Один пакет в секунду на адрес. Настройка адреса отменяет результат старого цикла.
func (m *meter) run(done <-chan struct{}) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-done:
			return
		case <-timer.C:
		}
		m.Lock()
		if m.Paused {
			m.Unlock()
			continue
		}
		if m.Demo {
			m.add(point{time.Now().UnixMilli(), m.example()})
			m.Unlock()
			continue
		}
		if m.Count%5 == 0 {
			next := readNetwork()
			if next.Active.Gateway != m.Nodes[0] || next.Active.Index != m.Network.Active.Index {
				m.Nodes[0] = next.Active.Gateway
				for i := range m.Points {
					m.Points[i].Values[0] = missing
				}
				m.log("network", "Сменился сетевой интерфейс. Статистика роутера начата заново")
			}
			m.Network = next
		}
		nodes, gen := m.Nodes, m.generation
		m.Unlock()
		p := point{Time: time.Now().UnixMilli()}
		var wg sync.WaitGroup
		for i, ip := range nodes {
			wg.Add(1)
			go func() { defer wg.Done(); p.Values[i] = probe("", ip) }()
		}
		wg.Wait()
		m.Lock()
		if gen == m.generation && !m.Paused {
			m.add(p)
		}
		m.Unlock()
	}
}

func (m *meter) snapshot(ms int64, guard modeStatus) []byte {
	m.Lock()
	defer m.Unlock()
	data := m.state
	data.Mode = guard
	end := len(data.Points)
	start := end
	for start > 0 && end-start < 900 && data.Points[start-1].Time >= ms {
		start--
	}
	data.Points = data.Points[start:end]
	b, _ := json.Marshal(data)
	return b
}

func (m *meter) export(w io.Writer) {
	m.Lock()
	data := append([]point(nil), m.Points...)
	nodes := m.Nodes
	m.Unlock()
	out := csv.NewWriter(w)
	out.Comma = ';'
	defer out.Flush()
	_ = out.Write([]string{"time_utc", "gateway_" + nodes[0], "control_" + nodes[1], "control_" + nodes[2], "target_" + nodes[3]})
	for _, p := range data {
		row := []string{time.UnixMilli(p.Time).UTC().Format(time.RFC3339Nano)}
		for _, v := range p.Values {
			switch v {
			case missing:
				row = append(row, "")
			case timeout:
				row = append(row, "timeout")
			default:
				row = append(row, strconv.Itoa(v))
			}
		}
		_ = out.Write(row)
	}
}

func (m *meter) control(cmd, value string) error {
	m.Lock()
	defer m.Unlock()
	switch cmd {
	case "pause":
		m.generation++
		m.Paused = !m.Paused
		if m.Paused {
			m.log("pause", "Измерения приостановлены")
		} else {
			m.log("start", "Измерения возобновлены")
		}
	case "target":
		return m.setTarget(value)
	case "reset":
		m.Paused = false
		m.reset()
	case "mark":
		m.log("mark", "Отметка игрока")
	default:
		return fmt.Errorf("Неизвестная команда")
	}
	return nil
}
