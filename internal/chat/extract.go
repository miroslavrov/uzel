// Package chat извлекает из тела запроса весь текст, который увидит модель.
package chat

import (
	"sort"
	"strings"
)

// Message — текст одного сообщения запроса со всеми вложенными частями:
// содержимым, вызовами инструментов и их результатами.
type Message struct {
	Index int
	Role  string
	Text  string
}

// служебные поля, значения которых не являются содержимым
var skipKeys = map[string]bool{"role": true, "type": true, "id": true, "tool_call_id": true, "tool_use_id": true, "media_type": true, "cache_control": true}

// Extract возвращает сообщения запроса в формате OpenAI или Anthropic.
// Описания инструментов и системная подсказка Anthropic идут отдельными сообщениями
// с отрицательными номерами.
func Extract(body map[string]any) []Message {
	var out []Message
	if sys, ok := body["system"]; ok {
		if t := collect(sys); t != "" {
			out = append(out, Message{Index: -1, Role: "system", Text: t})
		}
	}
	if tools, ok := body["tools"]; ok {
		if t := collect(tools); t != "" {
			out = append(out, Message{Index: -2, Role: "tools", Text: t})
		}
	}
	msgs, _ := body["messages"].([]any)
	for i, m := range msgs {
		role := ""
		if mm, ok := m.(map[string]any); ok {
			role, _ = mm["role"].(string)
		}
		if t := collect(m); t != "" {
			out = append(out, Message{Index: i, Role: role, Text: t})
		}
	}
	// Запросы завершения текста и прочие поля с пользовательским вводом.
	for _, k := range []string{"prompt", "input"} {
		if v, ok := body[k]; ok {
			if t := collect(v); t != "" {
				out = append(out, Message{Index: -3, Role: "user", Text: t})
			}
		}
	}
	return out
}

func collect(v any) string {
	var parts []string
	walk(v, &parts)
	return strings.Join(parts, "\n")
}

func walk(v any, parts *[]string) {
	switch x := v.(type) {
	case string:
		// Встроенные изображения и файлы не разбираются как текст.
		if strings.HasPrefix(x, "data:") {
			return
		}
		if strings.TrimSpace(x) != "" {
			*parts = append(*parts, x)
		}
	case []any:
		for _, e := range x {
			walk(e, parts)
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if skipKeys[k] {
				continue
			}
			walk(x[k], parts)
		}
	}
}

// Map возвращает копию тела запроса, в которой каждая строка, видимая модели,
// заменена результатом fn. Обходятся те же поля, что и в Extract.
func Map(body map[string]any, fn func(string) string) map[string]any {
	out := make(map[string]any, len(body))
	for k, v := range body {
		switch k {
		case "system", "tools", "messages", "prompt", "input":
			out[k] = mapValue(v, fn)
		default:
			out[k] = v
		}
	}
	return out
}

func mapValue(v any, fn func(string) string) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "data:") || strings.TrimSpace(x) == "" {
			return x
		}
		return fn(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = mapValue(e, fn)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if skipKeys[k] {
				out[k] = e
			} else {
				out[k] = mapValue(e, fn)
			}
		}
		return out
	}
	return v
}
