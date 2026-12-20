package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

// PermCheck — право пробной проверки текста в панели.
const PermCheck = "check.run"

// maxCheckText ограничивает размер проверяемого текста.
const maxCheckText = 256 << 10

func init() {
	// Пробная проверка показывает, что именно шлюз считает чувствительным,
	// поэтому доступна только тем, кто отвечает за политику.
	rolePerms[store.RoleAdmin][PermCheck] = true
	rolePerms[store.RoleSecurity][PermCheck] = true
}

// checkFinding — срабатывание для панели. Границы даны в единицах UTF-16:
// так их считает строка в браузере. Самого значения в ответе нет.
type checkFinding struct {
	Class   string `json:"class"`
	Rule    string `json:"rule"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Decoded bool   `json:"decoded,omitempty"`
}

type checkResponse struct {
	// Decision — что шлюз сделал бы с запросом к внешней модели.
	Decision string `json:"decision"`
	// PolicyDecision — действие, которого требует политика, до учёта того,
	// удалось ли маскирование и настроена ли локальная модель.
	PolicyDecision string         `json:"policy_decision"`
	Reason         string         `json:"reason"`
	Findings       []checkFinding `json:"findings"`
	PolicyVersion  int            `json:"policy_version"`
	// Masked — текст, который ушёл бы во внешнюю модель. Заполнен только при маскировании.
	Masked string `json:"masked,omitempty"`
	// Note уточняет решение: mask_failed, no_local_model, local_only.
	Note       string `json:"note,omitempty"`
	LocalModel string `json:"local_model,omitempty"`
}

// adminCheck показывает, как шлюз поступил бы с текстом, не отправляя его
// моделям. Текст проходит ту же проверку, что и настоящий запрос, и нигде не
// сохраняется: ни в журнале запросов, ни в перечне действий (туда попадает
// только факт проверки — кто и когда), ни в показателях.
func (g *Gateway) adminCheck(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCheckText+4096))
	if err != nil {
		writeError(w, 413, "request_too_large", "текст слишком большой: не больше 256 КБ")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		writeError(w, 400, "invalid_json", "тело запроса не является объектом JSON")
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeError(w, 400, "invalid_request", "вставьте текст для проверки")
		return
	}
	if len(in.Text) > maxCheckText {
		writeError(w, 413, "request_too_large", "текст слишком большой: не больше 256 КБ")
		return
	}
	if !utf8.ValidString(in.Text) {
		writeError(w, 400, "invalid_request", "текст должен быть в кодировке UTF-8")
		return
	}

	// Текст оформляется как запрос из одного сообщения: проверка и
	// маскирование идут тем же путём, что и для /v1/chat/completions.
	body := map[string]any{"messages": []any{map[string]any{"role": "user", "content": in.Text}}}
	res := g.Checker.Check(r.Context(), chat.Extract(body))

	out := checkResponse{
		PolicyDecision: string(res.Action),
		Reason:         res.Reason,
		Findings:       make([]checkFinding, 0, len(res.Findings)),
		PolicyVersion:  res.PolicyVersion,
	}
	for _, f := range res.Findings {
		out.Findings = append(out.Findings, checkFinding{
			Class: string(f.Class), Rule: f.Rule, Decoded: f.Decoded,
			Start: utf16Offset(in.Text, f.Start), End: utf16Offset(in.Text, f.End),
		})
	}

	action := res.Action
	if action == policy.Mask {
		if masked, _, ok := g.Checker.Mask(body, res.Findings); ok {
			if msgs := chat.Extract(masked); len(msgs) > 0 {
				out.Masked = msgs[0].Text
			}
		} else {
			// Замаскировать не удалось: как и настоящий запрос, текст остаётся в локальной зоне.
			action, out.Note = policy.Local, "mask_failed"
		}
	}
	if g.Mode == "local_only" && (action == policy.External || action == policy.Mask) {
		action, out.Masked, out.Note = policy.Local, "", "local_only"
	}
	if action == policy.Local {
		if id := g.Checker.Policy().LocalModel; id != "" {
			if m, ok := g.Models.Get(id); ok && m.Zone == models.ZoneLocal {
				out.LocalModel = id
			}
		}
		// Без локальной модели запрос к внешней модели был бы отклонён, а не пропущен.
		if out.LocalModel == "" && out.Note == "" {
			out.Note = "no_local_model"
		}
	}
	out.Decision = string(action)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, out)
}

// utf16Offset переводит смещение в байтах в смещение в единицах UTF-16.
func utf16Offset(s string, byteOff int) int {
	if byteOff <= 0 {
		return 0
	}
	if byteOff > len(s) {
		byteOff = len(s)
	}
	n := 0
	for _, r := range s[:byteOff] {
		n += utf16.RuneLen(r)
	}
	return n
}
