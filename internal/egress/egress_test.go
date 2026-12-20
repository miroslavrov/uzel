package egress

import (
	"crypto/tls"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAllowed(t *testing.T) {
	p := &Proxy{Allow: []string{"api.openai.com", "*.yandex.net:443", "model:9000", " "}}
	for addr, want := range map[string]bool{
		"api.openai.com:443": true, "API.OpenAI.com:80": true, "api.openai.com:8443": false,
		"llm.api.yandex.net:443": true, "yandex.net:443": false, "llm.api.yandex.net:80": false,
		"model:9000": true, "model:9001": false, "evil.com:443": false, "api.openai.com.evil.com:443": false, "без-порта": false,
	} {
		if got := p.Allowed(addr); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
}

func client(proxy string, token string) *http.Client {
	u, _ := url.Parse(proxy)
	if token != "" {
		u.User = url.UserPassword("uzel", token)
	}
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
}

func TestProxy(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Error("токен прокси ушёл дальше")
		}
		io.WriteString(w, "ответ модели")
	})
	plain := httptest.NewServer(handler)
	defer plain.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()
	other := httptest.NewServer(handler)
	defer other.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := &Proxy{Allow: []string{strings.TrimPrefix(plain.URL, "http://"), strings.TrimPrefix(secure.URL, "https://")}, Token: "секрет", Log: log}
	srv := httptest.NewServer(p)
	defer srv.Close()

	get := func(c *http.Client, target string) (int, string) {
		resp, err := c.Get(target)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	ok := client(srv.URL, "секрет")
	if code, body := get(ok, plain.URL); code != 200 || body != "ответ модели" {
		t.Errorf("разрешённый адрес по HTTP: %d %s", code, body)
	}
	if code, body := get(ok, secure.URL); code != 200 || body != "ответ модели" {
		t.Errorf("разрешённый адрес по HTTPS: %d %s", code, body)
	}
	if code, _ := get(ok, other.URL); code != 403 {
		t.Errorf("адрес не из списка: %d", code)
	}
	if code, body := get(ok, "https://"+strings.TrimPrefix(other.URL, "http://")); code != 0 || !strings.Contains(body, "Forbidden") {
		t.Errorf("туннель к адресу не из списка: %d %s", code, body)
	}
	if code, _ := get(client(srv.URL, "чужой"), plain.URL); code != 407 {
		t.Errorf("неверный токен: %d", code)
	}
	if code, _ := get(client(srv.URL, ""), plain.URL); code != 407 {
		t.Errorf("без токена: %d", code)
	}
}
