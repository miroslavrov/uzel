// Package egress — компонент исходящих соединений. Это прокси, через который
// шлюз обращается к внешним моделям. Он пропускает соединения только к адресам
// из списка разрешённых, поэтому шлюзу не нужен прямой выход в интернет:
// ошибка в настройке шлюза не может открыть путь к произвольному адресу.
package egress

import (
	"crypto/subtle"
	"encoding/base64"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"
)

// Proxy — прокси со списком разрешённых адресов.
type Proxy struct {
	// Allow — разрешённые адреса: «узел:порт», «узел» (порты 80 и 443)
	// или «*.домен» для всех поддоменов.
	Allow []string
	// Token — если задан, клиент обязан передать его паролем в Proxy-Authorization.
	Token string
	Log   *slog.Logger
	// Dial устанавливает исходящее соединение; по умолчанию net.Dialer.
	Dial func(network, addr string) (net.Conn, error)

	once    sync.Once
	forward *httputil.ReverseProxy
}

func (p *Proxy) dial(network, addr string) (net.Conn, error) {
	if p.Dial != nil {
		return p.Dial(network, addr)
	}
	return (&net.Dialer{Timeout: 15 * time.Second}).Dial(network, addr)
}

// Allowed сообщает, разрешено ли соединение с адресом «узел:порт».
func (p *Proxy) Allowed(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, rule := range p.Allow {
		rule = strings.ToLower(strings.TrimSpace(rule))
		if rule == "" {
			continue
		}
		rh, rp := rule, ""
		if h, pt, err := net.SplitHostPort(rule); err == nil {
			rh, rp = h, pt
		}
		if rp == "" && port != "80" && port != "443" {
			continue
		}
		if rp != "" && rp != port {
			continue
		}
		if rh == host || (strings.HasPrefix(rh, "*.") && strings.HasSuffix(host, rh[1:])) {
			return true
		}
	}
	return false
}

func (p *Proxy) authorized(r *http.Request) bool {
	if p.Token == "" {
		return true
	}
	h := r.Header.Get("Proxy-Authorization")
	if !strings.HasPrefix(h, "Basic ") {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(h[6:])
	if err != nil {
		return false
	}
	_, pass, _ := strings.Cut(string(raw), ":")
	return subtle.ConstantTimeCompare([]byte(pass), []byte(p.Token)) == 1
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect && !r.URL.IsAbs() {
		if r.URL.Path == "/healthz" {
			io.WriteString(w, "ok\n")
			return
		}
		http.Error(w, "это прокси исходящих соединений", http.StatusBadRequest)
		return
	}
	if !p.authorized(r) {
		w.Header().Set("Proxy-Authenticate", `Basic realm="uzel-egress"`)
		http.Error(w, "нужен токен", http.StatusProxyAuthRequired)
		return
	}
	target := r.Host
	if r.Method != http.MethodConnect {
		target = r.URL.Host
		if r.URL.Port() == "" {
			port := "80"
			if r.URL.Scheme == "https" {
				port = "443"
			}
			target = net.JoinHostPort(r.URL.Hostname(), port)
		}
	}
	if !p.Allowed(target) {
		p.Log.Warn("соединение отклонено", "target", target, "client", r.RemoteAddr)
		http.Error(w, "адрес не входит в список разрешённых", http.StatusForbidden)
		return
	}
	started := time.Now()
	if r.Method == http.MethodConnect {
		p.tunnel(w, r, target, started)
		return
	}
	p.once.Do(func() {
		p.forward = &httputil.ReverseProxy{
			Director:      func(*http.Request) {},
			FlushInterval: -1,
			Transport: &http.Transport{
				Dial:                  p.dial,
				ResponseHeaderTimeout: 5 * time.Minute,
				IdleConnTimeout:       90 * time.Second,
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				http.Error(w, "адрес недоступен", http.StatusBadGateway)
			},
		}
	})
	r.Header.Del("Proxy-Authorization")
	p.forward.ServeHTTP(w, r)
	p.Log.Info("запрос", "target", target, "ms", time.Since(started).Milliseconds())
}

// tunnel соединяет клиента с адресом и передаёт байты в обе стороны.
// Содержимое не разбирается и не записывается.
func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request, target string, started time.Time) {
	up, err := p.dial("tcp", target)
	if err != nil {
		http.Error(w, "адрес недоступен", http.StatusBadGateway)
		return
	}
	defer up.Close()
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "туннель не поддерживается", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
	var sent, received int64
	done := make(chan struct{}, 2)
	go func() {
		sent, _ = io.Copy(up, buf)
		if c, ok := up.(*net.TCPConn); ok {
			c.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		received, _ = io.Copy(client, up)
		done <- struct{}{}
	}()
	<-done
	// После закрытия одной стороны второй даётся время дочитать ответ.
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		up.Close()
		client.Close()
		<-done
	}
	p.Log.Info("туннель", "target", target, "sent", sent, "received", received, "ms", time.Since(started).Milliseconds())
}
