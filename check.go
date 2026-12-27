package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"time"
)

// Адрес и имя сертификата выбираем парой. Проверка доступна только для
// двух встроенных узлов. Пользовательский адрес игры сюда не попадает.
func checkDestination(node int) (ip, name string) {
	switch node {
	case 1:
		return controlA, "cloudflare-dns.com"
	case 2:
		return controlB, "dns.google"
	}
	return "", ""
}

// Замеряем одно новое соединение, включая TCP и проверку сертификата.
// Не передаем данные приложения и не записываем результат в историю ICMP.
func handshake(ctx context.Context, address string, config *tls.Config) (time.Duration, error) {
	dialer := tls.Dialer{Config: config}
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp4", address)
	if err != nil {
		return 0, err
	}
	elapsed := time.Since(start)
	conn.Close()
	return elapsed, nil
}

func (p *panel) checkTLS(parent context.Context, node int) (int64, error) {
	ip, name := checkDestination(node)
	if ip == "" || p.meter.Demo {
		return 0, errors.New("Проверка доступна только для Cloudflare и Google в обычном режиме")
	}
	if !p.checking.CompareAndSwap(false, true) {
		return 0, errors.New("Дождись завершения текущей проверки")
	}
	defer p.checking.Store(false)
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	elapsed, err := handshake(ctx, net.JoinHostPort(ip, "443"), &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12})
	if err == nil {
		return elapsed.Milliseconds(), nil
	}
	var cert *tls.CertificateVerificationError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return 0, errors.New("Нет ответа TLS за 4 секунды")
	case errors.As(err, &cert) || errors.As(err, &invalid):
		return 0, errors.New("Не удалось подтвердить сертификат узла")
	default:
		return 0, errors.New("Не удалось установить соединение TLS")
	}
}
