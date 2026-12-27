package main

import (
	"fmt"
	"net/http"
	"time"
)

// Канал окна остается открытым, даже когда браузер заморозил таймеры JavaScript.
// По нему не идут результаты проверок или ключи. Для данных есть отдельный /state.
func (p *panel) watchWindow(w http.ResponseWriter, r *http.Request) {
	control := http.NewResponseController(w)
	p.windows.Add(1)
	p.closing.Store(0)
	defer func() {
		p.last.Store(time.Now().Unix())
		p.windows.Add(-1)
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		// Дедлайн относится только к одной записи, не к сроку жизни окна.
		if err := control.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return
		}
		if _, err := fmt.Fprint(w, ": pingloom\n\n"); err != nil {
			return
		}
		if err := control.Flush(); err != nil {
			return
		}
		if err := control.SetWriteDeadline(time.Time{}); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-p.done:
			return
		case <-ticker.C:
		}
	}
}

// Явное закрытие дает время на перезагрузку окна. Запасной таймер нужен только
// когда исчезли и окно, и обычные запросы. После сна даем браузеру время вернуться.
func (p *panel) shouldStop(now, previous int64) bool {
	if p.windows.Load() > 0 {
		return false
	}
	if now-previous > 10 || now < previous {
		p.last.Store(now)
		if p.closing.Load() != 0 {
			p.closing.Store(now)
		}
		return false
	}
	closed := p.closing.Load()
	return now-p.last.Load() > 210 || closed > 0 && now-closed >= 5
}
