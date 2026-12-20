package chat

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExtractAllParts(t *testing.T) {
	raw := `{
	 "model":"m",
	 "tools":[{"type":"function","function":{"name":"read_file","description":"читает файл"}}],
	 "messages":[
	  {"role":"system","content":"ты помощник"},
	  {"role":"user","content":[{"type":"text","text":"привет"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]},
	  {"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\".env\"}"}}]},
	  {"role":"tool","tool_call_id":"c1","content":"TOKEN=abc"}
	 ]}`
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	msgs := Extract(body)
	if len(msgs) != 5 {
		t.Fatalf("ожидалось 5 сообщений, получено %d: %+v", len(msgs), msgs)
	}
	all := ""
	for _, m := range msgs {
		all += m.Text + "\n"
	}
	for _, want := range []string{"читает файл", "ты помощник", "привет", ".env", "TOKEN=abc"} {
		if !strings.Contains(all, want) {
			t.Errorf("в извлечённом тексте нет %q", want)
		}
	}
	if strings.Contains(all, "base64") || strings.Contains(all, "c1") {
		t.Errorf("служебные значения попали в текст: %q", all)
	}
	if msgs[len(msgs)-1].Role != "tool" || msgs[len(msgs)-1].Index != 3 {
		t.Errorf("последнее сообщение: %+v", msgs[len(msgs)-1])
	}
}
