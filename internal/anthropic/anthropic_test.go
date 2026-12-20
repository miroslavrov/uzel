package anthropic

import (
	"encoding/json"
	"strings"
	"testing"
)

func parse(t *testing.T, s string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func dump(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestToOpenAI(t *testing.T) {
	in := parse(t, `{
	  "model": "m", "max_tokens": 100, "stream": true, "stop_sequences": ["КОНЕЦ"],
	  "system": [{"type": "text", "text": "Ты помощник."}, {"type": "text", "text": "Отвечай кратко."}],
	  "tools": [{"name": "read", "description": "читает файл", "input_schema": {"type": "object"}}, {"type": "web_search_20250305", "name": "web_search"}],
	  "tool_choice": {"type": "tool", "name": "read"},
	  "messages": [
	    {"role": "user", "content": "открой файл"},
	    {"role": "assistant", "content": [{"type": "thinking", "thinking": "…"}, {"type": "text", "text": "Открываю."}, {"type": "tool_use", "id": "t1", "name": "read", "input": {"path": "a.txt"}}]},
	    {"role": "user", "content": [{"type": "tool_result", "tool_use_id": "t1", "content": [{"type": "text", "text": "содержимое"}]}, {"type": "text", "text": "что там?"}]},
	    {"role": "user", "content": [{"type": "text", "text": "и картинка"}, {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": "AAAA"}}]}
	  ]}`)
	out, err := ToOpenAI(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"max_tokens":100,"messages":[` +
		`{"content":"Ты помощник.\n\nОтвечай кратко.","role":"system"},` +
		`{"content":"открой файл","role":"user"},` +
		`{"content":"Открываю.","role":"assistant","tool_calls":[{"function":{"arguments":"{\"path\":\"a.txt\"}","name":"read"},"id":"t1","type":"function"}]},` +
		`{"content":"содержимое","role":"tool","tool_call_id":"t1"},` +
		`{"content":"что там?","role":"user"},` +
		`{"content":[{"text":"и картинка","type":"text"},{"image_url":{"url":"data:image/png;base64,AAAA"},"type":"image_url"}],"role":"user"}],` +
		`"model":"m","stop":["КОНЕЦ"],"stream":true,` +
		`"tool_choice":{"function":{"name":"read"},"type":"function"},` +
		`"tools":[{"function":{"description":"читает файл","name":"read","parameters":{"type":"object"}},"type":"function"}]}`
	if got := dump(out); got != want {
		t.Errorf("получено:\n%s\nожидалось:\n%s", got, want)
	}
	if _, err := ToOpenAI(parse(t, `{"messages":[{"role":"system","content":"x"}]}`)); err == nil {
		t.Error("неизвестная роль должна быть ошибкой")
	}
	if _, err := ToOpenAI(parse(t, `{"model":"m"}`)); err == nil {
		t.Error("запрос без сообщений должен быть ошибкой")
	}
}

func TestFromOpenAI(t *testing.T) {
	resp := parse(t, `{"id":"chatcmpl-1","choices":[{"finish_reason":"tool_calls","message":{"content":"Смотрю.","tool_calls":[{"id":"c1","function":{"name":"read","arguments":"{\"path\":\"a\"}"}}]}}],"usage":{"prompt_tokens":7,"completion_tokens":3}}`)
	want := `{"content":[{"text":"Смотрю.","type":"text"},{"id":"c1","input":{"path":"a"},"name":"read","type":"tool_use"}],"id":"msg_1","model":"m","role":"assistant","stop_reason":"tool_use","stop_sequence":null,"type":"message","usage":{"input_tokens":7,"output_tokens":3}}`
	if got := dump(FromOpenAI(resp, "m")); got != want {
		t.Errorf("получено:\n%s", got)
	}
}

func TestStream(t *testing.T) {
	s := NewStream("m")
	var names []string
	var all []Event
	feed := func(chunk string) {
		for _, e := range s.Feed(parse(t, chunk)) {
			names = append(names, e.Name)
			all = append(all, e)
		}
	}
	feed(`{"id":"chatcmpl-1","choices":[{"delta":{"role":"assistant","content":""}}]}`)
	feed(`{"choices":[{"delta":{"content":"При"}}]}`)
	feed(`{"choices":[{"delta":{"content":"вет"}}]}`)
	feed(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"read","arguments":""}}]}}]}`)
	feed(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"a\":1}"}}]}}]}`)
	feed(`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"c2","function":{"name":"ls","arguments":"{}"}}]}}]}`)
	feed(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
	feed(`{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}`)
	for _, e := range s.Finish() {
		names = append(names, e.Name)
		all = append(all, e)
	}
	want := "message_start content_block_start content_block_delta content_block_delta content_block_stop " +
		"content_block_start content_block_delta content_block_stop content_block_start content_block_delta content_block_stop message_delta message_stop"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("события:\n%s", got)
	}
	if got := dump(all[5].Data); got != `{"content_block":{"id":"c1","input":{},"name":"read","type":"tool_use"},"index":1,"type":"content_block_start"}` {
		t.Errorf("начало вызова инструмента: %s", got)
	}
	if got := dump(all[11].Data); got != `{"delta":{"stop_reason":"tool_use","stop_sequence":null},"type":"message_delta","usage":{"input_tokens":7,"output_tokens":3}}` {
		t.Errorf("завершение: %s", got)
	}
}
