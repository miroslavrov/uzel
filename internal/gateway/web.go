package gateway

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// webHandler раздаёт собранную панель. Неизвестные пути отдают index.html:
// маршруты панели обрабатываются в браузере.
func (g *Gateway) webHandler() http.Handler {
	files := http.FileServer(http.Dir(g.WebDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, 404, "not_found", "нет такого адреса")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/admin/api/") {
			writeError(w, 404, "not_found", "нет такого адреса")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		path := filepath.Join(g.WebDir, filepath.Clean("/"+r.URL.Path))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			if strings.HasPrefix(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(g.WebDir, "index.html"))
	})
}
