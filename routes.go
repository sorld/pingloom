package main

import (
	"strings"
	"time"
	"unicode"
)

// Windows может представить TUN как обычный Ethernet. В этом случае подсказку
// дают имя адаптера и описание драйвера. Частный IPv4 сам по себе ничего не доказывает.
func looksLikeTunnel(kind uint32, name, description string) bool {
	if kind == 131 {
		return true
	}
	labels := strings.FieldsFunc(strings.ToLower(name+" "+description), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	for _, word := range labels {
		switch word {
		case "tun", "tap", "wintun", "wireguard", "openvpn", "tailscale", "vpn", "tunnel", "туннель":
			return true
		}
		for _, prefix := range []string{"tun", "tap", "wg", "wintun"} {
			suffix, ok := strings.CutPrefix(word, prefix)
			if ok && suffix != "" && strings.Trim(suffix, "0123456789") == "" {
				return true
			}
		}
	}
	return false
}

func readNetwork() link {
	n, _ := readPaths("")
	return n
}

// Сначала Windows сообщает маршрут к каждому адресу. Внешние пробы используют
// именно системный маршрут. Никакой адаптер не выбираем в обход туннеля.
func (m *meter) applyNetwork(n link, routes [4]adapter) {
	var changed bool
	for i, next := range routes {
		old := m.Routes[i]
		if old == next {
			continue
		}
		// Обновление одной строки не должно смешивать два пути или сбрасывать соседние.
		if m.Count > 0 && m.Nodes[i] != "" {
			changed = true
			m.RouteSince[i] = time.Now().UnixMilli()
		}
	}
	if changed {
		m.log("network", "Изменился маршрут. Статистика затронутых адресов начата заново")
	}
	m.Network = n
	m.Routes = routes
	m.Nodes[0] = n.Active.Gateway
}
