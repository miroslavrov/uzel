// Команда uzel-egress запускает компонент исходящих соединений: прокси,
// который пропускает запросы шлюза только к разрешённым адресам внешних моделей.
package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/egress"
)

func main() {
	listen := flag.String("listen", envOr("UZEL_EGRESS_LISTEN", ":3128"), "адрес")
	allow := flag.String("allow", os.Getenv("UZEL_EGRESS_ALLOW"), "разрешённые адреса через запятую: узел, узел:порт или *.домен")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	p := &egress.Proxy{Allow: strings.Split(*allow, ","), Token: os.Getenv("UZEL_EGRESS_TOKEN"), Log: log}
	if strings.TrimSpace(*allow) == "" {
		log.Warn("список разрешённых адресов пуст: все соединения будут отклонены")
	}
	srv := &http.Server{Addr: *listen, Handler: p, ReadHeaderTimeout: 10 * time.Second}
	log.Info("компонент исходящих соединений запущен", "listen", *listen, "allow", p.Allow, "token", p.Token != "")
	if err := srv.ListenAndServe(); err != nil {
		log.Error("остановлен", "err", err)
		os.Exit(1)
	}
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
