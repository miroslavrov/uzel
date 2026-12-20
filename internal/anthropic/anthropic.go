// Package anthropic переводит запросы и ответы между форматом Anthropic
// Messages и форматом OpenAI Chat Completions. Шлюз принимает оба формата,
// а с моделями общается в одном — совместимом с OpenAI.
package anthropic

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ToOpenAI переводит тело запроса Messages в запрос Chat Completions.
func ToOpenAI(in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, k := range []string{"model", "max_tokens", "temperature", "top_p", "stream"} {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	if v, ok := in["stop_sequences"]; ok {
		out["stop"] = v
	}
	var msgs []any
	if sys := blocksText(in["system"]); sys != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": sys})
	}
	list, ok := in["messages"].([]any)
	if !ok {
		return nil, errors.New("messages: нужен массив сообщений")
	}
	for i, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("messages[%d]: нужен объект", i)
		}
		role, _ := m["role"].(string)
		switch role {
		case "user":
			msgs = append(msgs, userMessages(m["content"])...)
		case "assistant":
			msgs = append(msgs, assistantMessage(m["content"]))
		default:
			return nil, fmt.Errorf("messages[%d]: неизвестная роль %q", i, role)
		}
	}
	out["messages"] = msgs

	if tools, ok := in["tools"].([]any); ok {
		var fns []any
		for _, raw := range tools {
			t, _ := raw.(map[string]any)
			schema, ok := t["input_schema"]
			if !ok {
				// Встроенные инструменты поставщика у других моделей не работают.
				continue
			}
			fn := map[string]any{"name": t["name"], "parameters": schema}
			if d, ok := t["description"]; ok {
				fn["description"] = d
			}
			fns = append(fns, map[string]any{"type": "function", "function": fn})
		}
		if len(fns) > 0 {
			out["tools"] = fns
			if choice, ok := in["tool_choice"].(map[string]any); ok {
				switch choice["type"] {
				case "auto":
					out["tool_choice"] = "auto"
				case "any":
					out["tool_choice"] = "required"
				case "none":
					out["tool_choice"] = "none"
				case "tool":
					out["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": choice["name"]}}
				}
			}
		}
	}
	return out, nil
}

// blocksText собирает текст из строки или из списка текстовых блоков.
func blocksText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, raw := range x {
			if b, ok := raw.(map[string]any); ok && b["type"] == "text" {
				if t, _ := b["text"].(string); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return ""
}

// userMessages переводит сообщение пользователя. Результаты инструментов
// в формате OpenAI — отдельные сообщения с ролью tool, и идут они первыми.
func userMessages(content any) []any {
	blocks, ok := content.([]any)
	if !ok {
		s, _ := content.(string)
		return []any{map[string]any{"role": "user", "content": s}}
	}
	var out, parts []any
	onlyText := true
	for _, raw := range blocks {
		b, _ := raw.(map[string]any)
		switch b["type"] {
		case "text":
			parts = append(parts, map[string]any{"type": "text", "text": b["text"]})
		case "image":
			if src, ok := b["source"].(map[string]any); ok {
				url, _ := src["url"].(string)
				if src["type"] == "base64" {
					media, _ := src["media_type"].(string)
					data, _ := src["data"].(string)
					url = "data:" + media + ";base64," + data
				}
				if url != "" {
					parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
					onlyText = false
				}
			}
		case "tool_result":
			text := blocksText(b["content"])
			if b["is_error"] == true {
				text = "Ошибка: " + text
			}
			out = append(out, map[string]any{"role": "tool", "tool_call_id": b["tool_use_id"], "content": text})
		}
	}
	if len(parts) > 0 {
		if onlyText {
			out = append(out, map[string]any{"role": "user", "content": blocksText(blocks)})
		} else {
			out = append(out, map[string]any{"role": "user", "content": parts})
		}
	}
	return out
}

func assistantMessage(content any) any {
	msg := map[string]any{"role": "assistant"}
	blocks, ok := content.([]any)
	if !ok {
		msg["content"], _ = content.(string)
		return msg
	}
	var calls []any
	for _, raw := range blocks {
		b, _ := raw.(map[string]any)
		if b["type"] != "tool_use" {
			continue
		}
		args, err := json.Marshal(b["input"])
		if err != nil || b["input"] == nil {
			args = []byte("{}")
		}
		calls = append(calls, map[string]any{"id": b["id"], "type": "function", "function": map[string]any{"name": b["name"], "arguments": string(args)}})
	}
	if text := blocksText(blocks); text != "" {
		msg["content"] = text
	} else {
		msg["content"] = nil
	}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	return msg
}

func stopReason(finish any) string {
	switch finish {
	case "length":
		return "max_tokens"
	case "tool_calls", "function_call":
		return "tool_use"
	}
	return "end_turn"
}

func messageID(id any) string {
	s, _ := id.(string)
	if s == "" {
		s = "uzel"
	}
	return "msg_" + strings.TrimPrefix(s, "chatcmpl-")
}

func usageOf(v any) (in, out int) {
	u, _ := v.(map[string]any)
	a, _ := u["prompt_tokens"].(float64)
	b, _ := u["completion_tokens"].(float64)
	return int(a), int(b)
}

// FromOpenAI переводит ответ Chat Completions в ответ Messages.
func FromOpenAI(resp map[string]any, model string) map[string]any {
	content := []any{}
	var finish any
	if choices, _ := resp["choices"].([]any); len(choices) > 0 {
		choice, _ := choices[0].(map[string]any)
		finish = choice["finish_reason"]
		msg, _ := choice["message"].(map[string]any)
		if text, _ := msg["content"].(string); text != "" {
			content = append(content, map[string]any{"type": "text", "text": text})
		}
		calls, _ := msg["tool_calls"].([]any)
		for _, raw := range calls {
			call, _ := raw.(map[string]any)
			fn, _ := call["function"].(map[string]any)
			args, _ := fn["arguments"].(string)
			var input any
			if json.Unmarshal([]byte(args), &input) != nil || input == nil {
				input = map[string]any{}
			}
			content = append(content, map[string]any{"type": "tool_use", "id": call["id"], "name": fn["name"], "input": input})
		}
	}
	in, out := usageOf(resp["usage"])
	return map[string]any{
		"id": messageID(resp["id"]), "type": "message", "role": "assistant", "model": model,
		"content": content, "stop_reason": stopReason(finish), "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": in, "output_tokens": out},
	}
}

// Error — тело ошибки в формате Anthropic.
func Error(status int, msg string) map[string]any {
	kind := "api_error"
	switch status {
	case 400, 413:
		kind = "invalid_request_error"
	case 401:
		kind = "authentication_error"
	case 403:
		kind = "permission_error"
	case 404:
		kind = "not_found_error"
	case 429:
		kind = "rate_limit_error"
	}
	return map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": msg}}
}

// Event — событие потока Messages.
type Event struct {
	Name string
	Data map[string]any
}

// Stream переводит поток частей Chat Completions в события Messages.
type Stream struct {
	model   string
	started bool
	index   int    // номер открытого блока
	open    string // "", "text" или "tool"
	tool    int    // номер вызова инструмента в потоке OpenAI
	finish  any
	in, out int
}

// NewStream создаёт переводчик потока.
func NewStream(model string) *Stream { return &Stream{model: model, index: -1} }

func (s *Stream) start(id any) []Event {
	if s.started {
		return nil
	}
	s.started = true
	return []Event{{"message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": messageID(id), "type": "message", "role": "assistant", "model": s.model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
	}}}}
}

func (s *Stream) close() []Event {
	if s.open == "" {
		return nil
	}
	s.open = ""
	return []Event{{"content_block_stop", map[string]any{"type": "content_block_stop", "index": s.index}}}
}

func (s *Stream) begin(kind string, block map[string]any) []Event {
	ev := s.close()
	s.index++
	s.open = kind
	return append(ev, Event{"content_block_start", map[string]any{"type": "content_block_start", "index": s.index, "content_block": block}})
}

func (s *Stream) delta(d map[string]any) Event {
	return Event{"content_block_delta", map[string]any{"type": "content_block_delta", "index": s.index, "delta": d}}
}

// Feed принимает очередную часть ответа модели.
func (s *Stream) Feed(chunk map[string]any) []Event {
	ev := s.start(chunk["id"])
	if u, ok := chunk["usage"].(map[string]any); ok {
		s.in, s.out = usageOf(u)
	}
	choices, _ := chunk["choices"].([]any)
	if len(choices) == 0 {
		return ev
	}
	choice, _ := choices[0].(map[string]any)
	d, _ := choice["delta"].(map[string]any)
	if text, _ := d["content"].(string); text != "" {
		if s.open != "text" {
			ev = append(ev, s.begin("text", map[string]any{"type": "text", "text": ""})...)
		}
		ev = append(ev, s.delta(map[string]any{"type": "text_delta", "text": text}))
	}
	calls, _ := d["tool_calls"].([]any)
	for _, raw := range calls {
		call, _ := raw.(map[string]any)
		idx := 0
		if f, ok := call["index"].(float64); ok {
			idx = int(f)
		}
		fn, _ := call["function"].(map[string]any)
		if s.open != "tool" || idx != s.tool {
			s.tool = idx
			ev = append(ev, s.begin("tool", map[string]any{"type": "tool_use", "id": call["id"], "name": fn["name"], "input": map[string]any{}})...)
		}
		if args, _ := fn["arguments"].(string); args != "" {
			ev = append(ev, s.delta(map[string]any{"type": "input_json_delta", "partial_json": args}))
		}
	}
	if f := choice["finish_reason"]; f != nil {
		s.finish = f
	}
	return ev
}

// Finish закрывает поток.
func (s *Stream) Finish() []Event {
	ev := s.start(nil)
	ev = append(ev, s.close()...)
	return append(ev,
		Event{"message_delta", map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": stopReason(s.finish), "stop_sequence": nil},
			"usage": map[string]any{"input_tokens": s.in, "output_tokens": s.out}}},
		Event{"message_stop", map[string]any{"type": "message_stop"}})
}
