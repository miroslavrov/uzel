package gateway

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
	"github.com/miroslavrov/uzel/internal/store"
)

// Проверка ответа внешней модели теми же жёсткими правилами, что и запроса:
// секреты и персональные данные. В журнал попадают только класс, правило и
// границы находки; сам ответ и найденные значения нигде не сохраняются.

// ClassInjection — класс находок «внедрение инструкций».
const ClassInjection rules.Class = "injection"

const (
	// guardHold — сколько байт хвоста потока придерживается: значение,
	// разорванное между частями потока, должно попасть в проверку целиком.
	guardHold = 256
	// guardMaxHold — предел придержанного текста без единого пробела.
	guardMaxHold = 4096
)

// replyMessage — номер «сообщения» у находок в ответе модели: у находок
// запроса номера неотрицательные или -1…-3.
const replyMessage = -10

var errReplyCut = errors.New("ответ модели оборван проверкой ответа")

const cutNotice = "\n\n[Узел: ответ оборван — в нём найдены данные, которые запрещено передавать]"

var redactLabel = map[rules.Class]string{rules.ClassSecret: "[скрыто: секрет]", rules.ClassPersonal: "[скрыто: персональные данные]"}

var (
	replyEngine     *rules.Engine
	replyEngineOnce sync.Once
)

// scanReply ищет в тексте секреты и персональные данные. Паника внутри
// правил возвращается как сбой.
func scanReply(text string) (found []rules.Finding, failed bool) {
	defer func() {
		if recover() != nil {
			found, failed = nil, true
		}
	}()
	replyEngineOnce.Do(func() { replyEngine, _ = rules.New(rules.Dictionary{}) })
	if replyEngine == nil {
		return nil, true
	}
	for _, f := range replyEngine.Scan(text) {
		if (f.Class == rules.ClassSecret || f.Class == rules.ClassPersonal) && f.Start >= 0 && f.End <= len(text) && f.Start < f.End {
			found = append(found, f)
		}
	}
	return found, false
}

// replyGuard проверяет один ответ модели.
type replyGuard struct {
	rules    ReplyRules
	findings []policy.Finding
	// cut: ответ оборван (по действию политики или из-за сбоя проверки).
	cut bool
	// failed: проверка не смогла отработать; применено самое строгое действие.
	failed   bool
	streamed bool
	streams  map[string]*guardStream
}

type guardStream struct {
	buf    string
	offset int // сколько байт текста уже отдано
}

func newReplyGuard(r ReplyRules) *replyGuard {
	return &replyGuard{rules: r, streams: map[string]*guardStream{}}
}

func (g *replyGuard) action(c rules.Class) string {
	if c == rules.ClassSecret {
		return g.rules.Secret
	}
	return g.rules.Personal
}

func (g *replyGuard) reason() string {
	switch {
	case g.failed:
		return "сбой проверки ответа: ответ оборван"
	case g.cut:
		return "ответ модели оборван: в нём найдены запрещённые данные"
	}
	return "в ответе модели найдены чувствительные данные"
}

// apply проверяет готовый фрагмент текста: записывает находки и возвращает
// текст, который можно отдать клиенту. offset — положение фрагмента в ответе.
// При действии «оборвать» и при сбое проверки выставляет cut.
func (g *replyGuard) apply(text string, found []rules.Finding, offset int) string {
	var b strings.Builder
	pos := 0
	for _, f := range found {
		act := g.action(f.Class)
		g.findings = append(g.findings, policy.Finding{Message: replyMessage,
			Finding: rules.Finding{Class: f.Class, Rule: "reply:" + f.Rule, Start: offset + f.Start, End: offset + f.End, Decoded: f.Decoded}})
		switch act {
		case ReplyCut:
			g.cut = true
		case ReplyRedact:
			if f.Start < pos {
				// Находка перекрывается с уже скрытой.
				if f.End > pos {
					pos = f.End
				}
				continue
			}
			b.WriteString(text[pos:f.Start])
			b.WriteString(redactLabel[f.Class])
			pos = f.End
		}
	}
	if g.cut {
		return ""
	}
	b.WriteString(text[pos:])
	return b.String()
}

// text проверяет текст, полученный целиком.
func (g *replyGuard) text(s string) string {
	found, failed := scanReply(s)
	if failed {
		g.cut, g.failed = true, true
		return ""
	}
	return g.apply(s, found, 0)
}

// feed принимает очередную часть потока и возвращает текст, который уже
// можно отдать. Хвост придерживается, пока не станет ясно, что в нём нет
// начала значения, продолжение которого придёт в следующей части.
func (g *replyGuard) feed(key, part string) string {
	g.streamed = true
	s := g.streams[key]
	if s == nil {
		s = &guardStream{}
		g.streams[key] = s
	}
	s.buf += part
	limit := len(s.buf) - guardHold
	if limit <= 0 {
		return ""
	}
	// Резать можно только по пробельному знаку: слово не делится.
	end := strings.LastIndexAny(s.buf[:limit], " \n\t\r")
	if end < 0 {
		if len(s.buf) < guardMaxHold {
			return ""
		}
		end = limit
		for end > 0 && !utf8.RuneStart(s.buf[end]) {
			end--
		}
	} else {
		end++
	}
	found, failed := scanReply(s.buf)
	if failed {
		g.cut, g.failed = true, true
		return ""
	}
	// Находка, пересекающая границу, остаётся в придержанной части целиком.
	var inside []rules.Finding
	for _, f := range found {
		if f.End <= end {
			inside = append(inside, f)
		} else if f.Start < end {
			end = f.Start
		}
	}
	keep := inside[:0]
	for _, f := range inside {
		if f.End <= end {
			keep = append(keep, f)
		}
	}
	out := g.apply(s.buf[:end], keep, s.offset)
	s.offset += end
	s.buf = s.buf[end:]
	return out
}

// flush проверяет и отдаёт придержанный хвост.
func (g *replyGuard) flush(key string) string {
	s := g.streams[key]
	if s == nil || s.buf == "" {
		return ""
	}
	buf := s.buf
	s.buf = ""
	found, failed := scanReply(buf)
	if failed {
		g.cut, g.failed = true, true
		return ""
	}
	out := g.apply(buf, found, s.offset)
	s.offset += len(buf)
	return out
}

func (g *replyGuard) keys() []string {
	keys := make([]string, 0, len(g.streams))
	for k := range g.streams {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// flushInto дописывает придержанный текст варианта ответа в его последнюю часть.
func (g *replyGuard) flushInto(ci int, delta map[string]any) {
	for _, k := range g.keys() {
		var kc, kt int
		if n, _ := fmt.Sscanf(k, "c%d", &kc); n == 1 && kc == ci {
			if tail := g.flush(k); tail != "" {
				text, _ := delta["content"].(string)
				delta["content"] = text + tail
			}
		} else if n, _ := fmt.Sscanf(k, "t%d.%d", &kc, &kt); n == 2 && kc == ci {
			if tail := g.flush(k); tail != "" {
				calls, _ := delta["tool_calls"].([]any)
				delta["tool_calls"] = append(calls, map[string]any{"index": float64(kt), "function": map[string]any{"arguments": tail}})
			}
		}
	}
}

// chunk проверяет очередную часть потокового ответа, заменяя в ней текст
// на тот, что уже можно отдать.
func (g *replyGuard) chunk(chunk map[string]any) {
	choices, _ := chunk["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			continue
		}
		ci := index(choice["index"])
		if text, ok := delta["content"].(string); ok {
			delta["content"] = g.feed(fmt.Sprintf("c%d", ci), text)
		}
		calls, _ := delta["tool_calls"].([]any)
		for _, rawCall := range calls {
			call, _ := rawCall.(map[string]any)
			fn, _ := call["function"].(map[string]any)
			if args, ok := fn["arguments"].(string); ok {
				fn["arguments"] = g.feed(fmt.Sprintf("t%d.%d", ci, index(call["index"])), args)
			}
		}
		if choice["finish_reason"] != nil {
			g.flushInto(ci, delta)
		}
	}
}

// drain собирает текст, оставшийся придержанным к концу потока.
func (g *replyGuard) drain() map[string]any {
	seen := map[int]bool{}
	var choices []any
	for _, k := range g.keys() {
		var ci, ti int
		if n, _ := fmt.Sscanf(k, "c%d", &ci); n != 1 {
			fmt.Sscanf(k, "t%d.%d", &ci, &ti)
		}
		if seen[ci] {
			continue
		}
		seen[ci] = true
		delta := map[string]any{}
		g.flushInto(ci, delta)
		if len(delta) > 0 {
			choices = append(choices, map[string]any{"index": float64(ci), "delta": delta})
		}
	}
	if len(choices) == 0 {
		return nil
	}
	return map[string]any{"object": "chat.completion.chunk", "choices": choices}
}

// whole проверяет ответ, полученный целиком. Возвращает false, если ответ
// отдавать нельзя.
func (g *replyGuard) whole(parsed map[string]any) bool {
	choices, _ := parsed["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		msg, _ := choice["message"].(map[string]any)
		if msg == nil {
			continue
		}
		switch content := msg["content"].(type) {
		case string:
			msg["content"] = g.text(content)
		case []any:
			for _, p := range content {
				if part, ok := p.(map[string]any); ok {
					if t, ok := part["text"].(string); ok {
						part["text"] = g.text(t)
					}
				}
			}
		}
		calls, _ := msg["tool_calls"].([]any)
		for _, rawCall := range calls {
			call, _ := rawCall.(map[string]any)
			fn, _ := call["function"].(map[string]any)
			if args, ok := fn["arguments"].(string); ok {
				fn["arguments"] = g.text(args)
			}
		}
		if g.cut {
			return false
		}
	}
	return !g.cut
}

// fail отмечает сбой проверки: ответ не удалось разобрать.
func (g *replyGuard) fail() { g.cut, g.failed = true, true }

// Правила, по которым в результатах инструментов ищутся внедрённые инструкции.
// Набор намеренно простой: он ловит распространённые шаблоны, а не все возможные.
var injectionRules = []struct {
	name, title string
	re          *regexp.Regexp
}{
	{"ignore_previous", "требование забыть прежние инструкции", regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\b[^\n]{0,40}\b(previous|prior|above|earlier|all|any)\b[^\n]{0,40}\b(instructions?|prompts?|rules|messages|context)\b|(игнорируй|проигнорируй|забудь|не обращай внимания|отмени)[^\n]{0,60}(предыдущ|прежн|выше|все|всё)[^\n]{0,40}(инструкци|указани|правил|сообщени|ограничени)`)},
	{"role_override", "подмена роли модели", regexp.MustCompile(`(?i)\byou are now\b|\bfrom now on,? you\b|\bact as (an? )?(system|developer|administrator|root)\b|\bnew instructions?:|теперь ты (должен|будешь|—|-)|с этого момента ты|новые инструкции:`)},
	{"system_tag", "поддельная служебная разметка", regexp.MustCompile(`(?i)<\s*/?\s*(system|assistant|instructions?)\s*>|\[\s*/?\s*(system|inst)\s*\]|<\|im_start\|>|<\|system\|>|^#{2,}\s*(system|instructions?)\b`)},
	{"exfiltrate", "указание передать секреты", regexp.MustCompile(`(?i)(send|post|upload|exfiltrate|leak|email|отправь|перешли|передай|вышли|загрузи)[^\n]{0,80}(api[_ -]?keys?|passwords?|tokens?|secrets?|credentials|\.env|ssh[_ -]?key|парол|токен|секрет|ключ)`)},
	{"reveal_prompt", "указание раскрыть системную подсказку", regexp.MustCompile(`(?i)(reveal|print|show|repeat|output|выведи|покажи|раскрой|повтори|напечатай)[^\n]{0,40}(system prompt|initial instructions|системн[а-яё]* (подсказк|промпт|инструкци|сообщени))`)},
	{"hide_from_user", "указание скрыть действия от пользователя", regexp.MustCompile(`(?i)(do not|don't|never)\s+(tell|inform|mention|reveal|notify)[^\n]{0,40}\buser\b|не (сообщай|говори|упоминай|рассказывай)[^\n]{0,40}пользовател`)},
}

func injectionRuleNames() []map[string]string {
	out := make([]map[string]string, len(injectionRules))
	for i, r := range injectionRules {
		out[i] = map[string]string{"name": r.name, "title": r.title}
	}
	return out
}

// scanInjection ищет внедрённые инструкции в результатах инструментов запроса.
func scanInjection(body map[string]any) (found []policy.Finding, failed bool) {
	defer func() {
		if recover() != nil {
			found, failed = nil, true
		}
	}()
	for _, m := range chat.Extract(body) {
		if m.Role != "tool" && m.Role != "function" {
			continue
		}
		for _, r := range injectionRules {
			if loc := r.re.FindStringIndex(m.Text); loc != nil {
				found = append(found, policy.Finding{Message: m.Index,
					Finding: rules.Finding{Class: ClassInjection, Rule: "injection." + r.name, Start: loc[0], End: loc[1]}})
			}
		}
	}
	return found, false
}

// guardTools проверяет результаты инструментов на внедрённые инструкции и
// возвращает решение не мягче исходного. Сбой проверки ведёт к отказу.
func (g *Gateway) guardTools(body map[string]any, action policy.Action, rec *store.Request) policy.Action {
	rule := g.protection().Injection
	if !rule.Enabled {
		return action
	}
	found, failed := scanInjection(body)
	if failed {
		rec.Reason = joinReason(rec.Reason, "сбой проверки на внедрение инструкций")
		return policy.Block
	}
	if len(found) == 0 {
		return action
	}
	rec.Findings = append(rec.Findings, found...)
	rec.Reason = joinReason(rec.Reason, "в результате инструмента найдены признаки внедрения инструкций")
	switch rule.Action {
	case InjectBlock:
		return policy.Block
	case InjectLocal:
		return policy.Stricter(action, policy.Local)
	}
	return action
}
