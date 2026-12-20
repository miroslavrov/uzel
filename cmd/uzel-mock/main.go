// Команда uzel-mock — учебная модель с API, совместимым с OpenAI.
// Нужна для демонстрации и тестов без настоящей модели: отвечает коротким текстом
// и сообщает, какой экземпляр принял запрос.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

func main() {
	listen := flag.String("listen", ":9000", "адрес")
	name := flag.String("name", envOr("MOCK_NAME", "mock"), "имя экземпляра")
	delay := flag.Duration("delay", 30*time.Millisecond, "пауза между словами потокового ответа")
	demoDB := flag.String("demo-db", "", "адрес PostgreSQL: вместо запуска модели наполнить журнал демонстрационными данными")
	demoDays := flag.Int("demo-days", 60, "за сколько дней создать демонстрационные данные")
	demoPerDay := flag.Int("demo-per-day", 1500, "сколько запросов в рабочий день в конце периода")
	flag.Parse()
	if *demoDB != "" {
		if err := runDemo(context.Background(), *demoDB, *demoDays, *demoPerDay); err != nil {
			log.Fatal(err)
		}
		return
	}

	http.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Content any `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"error":{"message":"bad json"}}`, 400)
			return
		}
		raw, _ := json.Marshal(in.Messages)
		promptTokens := utf8.RuneCount(raw)/4 + 1
		last := ""
		if n := len(in.Messages); n > 0 {
			last = text(in.Messages[n-1].Content)
		}
		answer := fmt.Sprintf("Ответ учебной модели «%s» (%s). Сообщений в запросе: %d. Последнее: %s", *name, in.Model, len(in.Messages), clip(last, 300))
		if len(in.Messages) > 0 && strings.HasPrefix(text(in.Messages[0].Content), detectorPrefix) {
			// Запрос детектора: настоящая модель оценивает смысл текста,
			// учебная ищет характерные пометки.
			answer = fmt.Sprintf(`{"internal": %t}`, looksInternal(last))
		} else {
			// Учебная модель показывает, что именно она получила: так видно,
			// что до внешней модели доходят метки, а не исходные значения.
			log.Printf("%s получила: %s", *name, clip(last, 300))
		}
		words := strings.Fields(answer)
		usage := map[string]int{"prompt_tokens": promptTokens, "completion_tokens": len(words), "total_tokens": promptTokens + len(words)}
		id := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())

		if !in.Stream {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"id": id, "object": "chat.completion", "created": time.Now().Unix(), "model": in.Model,
				"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": answer}}},
				"usage":   usage,
			})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		send := func(v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if fl != nil {
				fl.Flush()
			}
		}
		for i, word := range words {
			if i > 0 {
				word = " " + word
			}
			send(map[string]any{"id": id, "object": "chat.completion.chunk", "model": in.Model,
				"choices": []any{map[string]any{"index": 0, "delta": map[string]string{"content": word}}}})
			time.Sleep(*delay)
		}
		send(map[string]any{"id": id, "object": "chat.completion.chunk", "model": in.Model,
			"choices": []any{map[string]any{"index": 0, "delta": map[string]string{}, "finish_reason": "stop"}}})
		send(map[string]any{"id": id, "object": "chat.completion.chunk", "model": in.Model, "choices": []any{}, "usage": usage})
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	// Приём веб-хуков оповещений шлюза: в журнал попадают подпись и тело.
	http.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		log.Printf("%s: оповещение, подпись %s, время %s: %s", *name, r.Header.Get("X-Uzel-Signature"), r.Header.Get("X-Uzel-Timestamp"), body)
		w.WriteHeader(204)
	})
	log.Printf("учебная модель %s слушает %s", *name, *listen)
	log.Fatal(http.ListenAndServe(*listen, nil))
}

const detectorPrefix = "Ты — классификатор текста"

var internalMarks = []string{"конфиденциально", "коммерческая тайна", "коммерческую тайну", "для служебного пользования", "не для распространения", "внутренний документ"}

func looksInternal(s string) bool {
	s = strings.ToLower(s)
	for _, m := range internalMarks {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// text собирает текст сообщения из строки или списка частей.
func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, e := range x {
			if m, ok := e.(map[string]any); ok {
				if t, _ := m["text"].(string); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func clip(s string, max int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return string(r)
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
