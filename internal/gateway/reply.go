package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"github.com/miroslavrov/uzel/internal/anthropic"
	"github.com/miroslavrov/uzel/internal/mask"
)

// reply передаёт ответ модели клиенту. По пути он возвращает замаскированные
// значения на место и, если клиент пришёл через вход Anthropic, переводит
// ответ в его формат. Когда не нужно ни то ни другое, ответ идёт без изменений.
type reply struct {
	w      http.ResponseWriter
	api    string
	model  string
	masker *mask.Masker

	streams map[string]*mask.Stream
	events  *anthropic.Stream
	ended   bool

	// guard — проверка ответа (cabinet_guard.go); действует только для внешней модели.
	guard    *replyGuard
	external bool
}

func (o *reply) guarded() bool { return o.guard != nil && o.external }

func (o *reply) passthrough() bool { return o.api == apiOpenAI && o.masker == nil && !o.guarded() }

// whole отдаёт ответ, полученный целиком.
func (o *reply) whole(status int, contentType string, data []byte) {
	w := o.w
	var parsed map[string]any
	if o.guarded() && status < 400 && (json.Unmarshal(data, &parsed) != nil || !o.guard.whole(parsed)) {
		// Ответ не прошёл проверку или не разобран: клиенту он не отдаётся.
		if parsed == nil {
			o.guard.fail()
		}
		apiError(w, o.api, 502, "response_blocked", "ответ модели остановлен проверкой ответа: "+o.guard.reason())
		return
	}
	if o.passthrough() || (parsed == nil && json.Unmarshal(data, &parsed) != nil) {
		if o.api == apiAnthropic {
			writeJSON(w, status, anthropic.Error(status, "модель вернула ответ, который не удалось разобрать"))
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		w.Write(data)
		return
	}
	if o.masker != nil {
		o.masker.RestoreValue(parsed)
	}
	if o.api == apiAnthropic {
		if status >= 400 {
			msg := "ошибка модели"
			if e, ok := parsed["error"].(map[string]any); ok {
				if s, _ := e["message"].(string); s != "" {
					msg = s
				}
			}
			writeJSON(w, status, anthropic.Error(status, msg))
			return
		}
		parsed = anthropic.FromOpenAI(parsed, o.model)
	}
	writeJSON(w, status, parsed)
}

// line принимает строку потока от модели.
func (o *reply) line(line []byte) error {
	if o.passthrough() {
		_, err := o.w.Write(line)
		return err
	}
	if !bytes.HasPrefix(line, []byte("data:")) {
		return nil
	}
	data := bytes.TrimSpace(line[5:])
	if bytes.Equal(data, []byte("[DONE]")) {
		return o.end()
	}
	var chunk map[string]any
	if json.Unmarshal(data, &chunk) != nil {
		return nil
	}
	if o.guarded() {
		if o.guard.chunk(chunk); o.guard.cut {
			return o.cutStream()
		}
	}
	if o.masker != nil {
		o.restore(chunk)
	}
	return o.emit(chunk)
}

// cutStream обрывает потоковый ответ: клиент получает пояснение и корректное
// окончание потока, придержанный непроверенный текст не отдаётся.
func (o *reply) cutStream() error {
	o.guard.streams = map[string]*guardStream{}
	o.emit(map[string]any{"object": "chat.completion.chunk", "choices": []any{
		map[string]any{"index": float64(0), "delta": map[string]any{"content": cutNotice}, "finish_reason": "content_filter"},
	}})
	o.end()
	return errReplyCut
}

// end завершает поток: отдаёт придержанный текст и закрывающие записи.
func (o *reply) end() error {
	if o.passthrough() || o.ended {
		return nil
	}
	o.ended = true
	if o.guarded() {
		tail := o.guard.drain()
		if o.guard.cut {
			o.guard.streams = map[string]*guardStream{}
			tail = map[string]any{"object": "chat.completion.chunk", "choices": []any{
				map[string]any{"index": float64(0), "delta": map[string]any{"content": cutNotice}, "finish_reason": "content_filter"},
			}}
		}
		if tail != nil {
			if o.masker != nil {
				o.restore(tail)
			}
			if err := o.emit(tail); err != nil {
				return err
			}
		}
	}
	if tail := o.drain(); tail != nil {
		if err := o.emit(tail); err != nil {
			return err
		}
	}
	if o.api == apiAnthropic {
		if o.events == nil {
			o.events = anthropic.NewStream(o.model)
		}
		return o.write(o.events.Finish())
	}
	_, err := fmt.Fprint(o.w, "data: [DONE]\n\n")
	return err
}

func (o *reply) emit(chunk map[string]any) error {
	if o.api == apiAnthropic {
		if o.events == nil {
			o.events = anthropic.NewStream(o.model)
		}
		return o.write(o.events.Feed(chunk))
	}
	b, err := json.Marshal(chunk)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(o.w, "data: %s\n\n", b)
	return err
}

func (o *reply) write(events []anthropic.Event) error {
	for _, e := range events {
		b, err := json.Marshal(e.Data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(o.w, "event: %s\ndata: %s\n\n", e.Name, b); err != nil {
			return err
		}
	}
	return nil
}

func (o *reply) stream(key string, escaped bool) *mask.Stream {
	if o.streams == nil {
		o.streams = map[string]*mask.Stream{}
	}
	s, ok := o.streams[key]
	if !ok {
		s = o.masker.NewStream(escaped)
		o.streams[key] = s
	}
	return s
}

func index(v any) int {
	f, _ := v.(float64)
	return int(f)
}

// restore возвращает значения в очередной части потока. Текст и аргументы
// каждого вызова инструмента разбираются отдельно: метка может быть
// разорвана между частями.
func (o *reply) restore(chunk map[string]any) {
	choices, _ := chunk["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			continue
		}
		ci := index(choice["index"])
		if text, ok := delta["content"].(string); ok {
			delta["content"] = o.stream(fmt.Sprintf("c%d", ci), false).Feed(text)
		}
		calls, _ := delta["tool_calls"].([]any)
		for _, rawCall := range calls {
			call, _ := rawCall.(map[string]any)
			fn, _ := call["function"].(map[string]any)
			if args, ok := fn["arguments"].(string); ok {
				fn["arguments"] = o.stream(fmt.Sprintf("t%d.%d", ci, index(call["index"])), true).Feed(args)
			}
		}
		if choice["finish_reason"] != nil {
			o.flushInto(ci, delta)
		}
	}
}

// flushInto дописывает придержанный текст варианта ответа в его последнюю часть.
func (o *reply) flushInto(ci int, delta map[string]any) {
	keys := make([]string, 0, len(o.streams))
	for k := range o.streams {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var kc, kt int
		if n, _ := fmt.Sscanf(k, "c%d", &kc); n == 1 && kc == ci {
			if tail := o.streams[k].Flush(); tail != "" {
				text, _ := delta["content"].(string)
				delta["content"] = tail + text
			}
		} else if n, _ := fmt.Sscanf(k, "t%d.%d", &kc, &kt); n == 2 && kc == ci {
			if tail := o.streams[k].Flush(); tail != "" {
				calls, _ := delta["tool_calls"].([]any)
				delta["tool_calls"] = append(calls, map[string]any{"index": float64(kt), "function": map[string]any{"arguments": tail}})
			}
		}
	}
}

// drain собирает текст, оставшийся придержанным к концу потока.
func (o *reply) drain() map[string]any {
	seen := map[int]bool{}
	var choices []any
	keys := make([]string, 0, len(o.streams))
	for k := range o.streams {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var ci, ti int
		if n, _ := fmt.Sscanf(k, "c%d", &ci); n != 1 {
			fmt.Sscanf(k, "t%d.%d", &ci, &ti)
		}
		if seen[ci] {
			continue
		}
		seen[ci] = true
		delta := map[string]any{}
		o.flushInto(ci, delta)
		if len(delta) > 0 {
			choices = append(choices, map[string]any{"index": float64(ci), "delta": delta})
		}
	}
	if len(choices) == 0 {
		return nil
	}
	return map[string]any{"object": "chat.completion.chunk", "choices": choices}
}
