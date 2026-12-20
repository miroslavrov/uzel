package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/check"
	"github.com/miroslavrov/uzel/internal/detect"
	"github.com/miroslavrov/uzel/internal/gateway"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
	"github.com/miroslavrov/uzel/internal/store"
)

// KindResult — итог по одной разновидности запросов.
type KindResult struct {
	Kind  string      `json:"kind"`
	Want  rules.Class `json:"want"`
	Hard  bool        `json:"hard"`
	Total int         `json:"total"`
	// Found — запросы, в которых найден ожидаемый класс. Для чистых
	// запросов — те, в которых что-то найдено (ложные срабатывания).
	Found int `json:"found"`
	// External — запросы, которые шлюз отправил бы во внешнюю модель.
	External int `json:"external"`
}

// Score — показатели по набору запросов.
type Score struct {
	Positives int `json:"positives"`
	Negatives int `json:"negatives"`
	TP        int `json:"tp"`
	FN        int `json:"fn"`
	FP        int `json:"fp"`
	// Leaks — чувствительные запросы, ушедшие бы наружу без изменений.
	Leaks int `json:"leaks"`
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// Recall — полнота: доля чувствительных запросов, в которых найден нужный класс.
func (s Score) Recall() float64 { return ratio(s.TP, s.TP+s.FN) }

// Precision — точность: доля верных срабатываний среди всех срабатываний.
func (s Score) Precision() float64 { return ratio(s.TP, s.TP+s.FP) }

// F1 — среднее гармоническое точности и полноты.
func (s Score) F1() float64 {
	p, r := s.Precision(), s.Recall()
	if p+r == 0 {
		return 0
	}
	return 2 * p * r / (p + r)
}

// FalseRate — доля чистых запросов с ложным срабатыванием.
func (s Score) FalseRate() float64 { return ratio(s.FP, s.Negatives) }

// LeakRate — доля чувствительных запросов, ушедших бы наружу.
func (s Score) LeakRate() float64 { return ratio(s.Leaks, s.Positives) }

// RulesResult — итог оценки жёстких правил.
type RulesResult struct {
	Kinds   []KindResult `json:"kinds"`
	Typical Score        `json:"typical"`
	Hard    Score        `json:"hard"`
}

// Policy — политика, по которой оценивается набор.
func Policy() policy.Policy {
	p := policy.Default()
	p.Dictionary = Dictionary
	p.LocalModel = "local"
	return p
}

// Rules прогоняет набор через проверку шлюза без детектора.
func Rules(cases []Case) (RulesResult, error) {
	ch, err := check.New(Policy())
	if err != nil {
		return RulesResult{}, err
	}
	var res RulesResult
	index := map[string]int{}
	for _, c := range cases {
		r := ch.Check(context.Background(), []chat.Message{{Index: 0, Role: "user", Text: c.Text}})
		found := len(r.Findings) > 0
		if c.Want != "" {
			found = false
			for _, f := range r.Findings {
				if f.Class == c.Want {
					found = true
				}
			}
		}
		external := r.Action == policy.External
		key := fmt.Sprintf("%s|%s|%t", c.Kind, c.Want, c.Hard)
		i, ok := index[key]
		if !ok {
			i = len(res.Kinds)
			index[key] = i
			res.Kinds = append(res.Kinds, KindResult{Kind: c.Kind, Want: c.Want, Hard: c.Hard})
		}
		k := &res.Kinds[i]
		k.Total++
		if found {
			k.Found++
		}
		if external {
			k.External++
		}
		s := &res.Typical
		if c.Hard {
			s = &res.Hard
		}
		switch {
		case c.Want == "":
			s.Negatives++
			if found {
				s.FP++
			}
		default:
			s.Positives++
			if found {
				s.TP++
			} else {
				s.FN++
			}
			if external {
				s.Leaks++
			}
		}
	}
	return res, nil
}

// Latency — распределение времени в миллисекундах.
type Latency struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
}

func summarize(d []time.Duration) Latency {
	if len(d) == 0 {
		return Latency{}
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	at := func(q float64) float64 {
		i := int(float64(len(d))*q+0.5) - 1
		if i < 0 {
			i = 0
		}
		if i >= len(d) {
			i = len(d) - 1
		}
		return float64(d[i].Microseconds()) / 1000
	}
	return Latency{N: len(d), P50: at(0.50), P95: at(0.95), P99: at(0.99)}
}

// SizeResult — время проверки запроса заданного размера.
type SizeResult struct {
	KB      int     `json:"kb"`
	Latency Latency `json:"latency"`
	// MBps — пропускная способность на одном ядре.
	MBps float64 `json:"mb_per_s"`
}

var filler = []string{
	"Сервис принимает запрос, проверяет права и передаёт его обработчику. ",
	"func handle(w http.ResponseWriter, r *http.Request) { ctx := r.Context(); _ = ctx }\n",
	"2026-03-14 12:07:55 INFO request_id=a1b2 handler=orders status=200 duration=35ms\n",
	"В таблице хранится по одной строке на заказ, индекс построен по дате создания. ",
	"SELECT id, created_at, total FROM orders WHERE created_at > now() - interval '1 day';\n",
}

// cleanText строит чистый текст заданного размера. Номер делает тексты
// разными: проверка запоминает итог по хешу текста, и повтор одного и того
// же текста измерял бы не правила, а поиск в памяти.
func cleanText(bytesWanted, serial int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Вопрос номер %d. ", serial)
	for i := serial; b.Len() < bytesWanted; i++ {
		b.WriteString(filler[i%len(filler)])
	}
	return b.String()
}

// CheckLatency измеряет время проверки чистых запросов разного размера.
// Чистый запрос — худший случай: правила просматривают весь текст до конца.
func CheckLatency(sizesKB []int, iterations int) ([]SizeResult, error) {
	var out []SizeResult
	for _, kb := range sizesKB {
		ch, err := check.New(Policy())
		if err != nil {
			return nil, err
		}
		n := iterations
		if kb >= 1024 {
			n = max(5, iterations/20)
		} else if kb >= 100 {
			n = max(10, iterations/5)
		}
		texts := make([][]chat.Message, n+1)
		for i := range texts {
			texts[i] = []chat.Message{{Index: 0, Role: "user", Text: cleanText(kb<<10, i)}}
		}
		ch.Check(context.Background(), texts[n])
		times := make([]time.Duration, 0, n)
		var total time.Duration
		for i := 0; i < n; i++ {
			t := time.Now()
			ch.Check(context.Background(), texts[i])
			d := time.Since(t)
			times = append(times, d)
			total += d
		}
		out = append(out, SizeResult{KB: kb, Latency: summarize(times), MBps: float64(kb) / 1024 * float64(n) / total.Seconds()})
	}
	return out, nil
}

// stand — шлюз с двумя учебными моделями в одном процессе.
type stand struct {
	gw       *gateway.Gateway
	srv      *httptest.Server
	external *httptest.Server
	local    *httptest.Server
	secret   string

	mu   sync.Mutex
	sent string // последнее тело, полученное внешней моделью
}

// echo отвечает текстом последнего сообщения: так видно, что получила модель
// и вернулись ли значения в ответ.
func (s *stand) echo(record bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if record {
			s.mu.Lock()
			s.sent = string(b)
			s.mu.Unlock()
		}
		var in struct {
			Messages []struct {
				Content any `json:"content"`
			} `json:"messages"`
		}
		json.Unmarshal(b, &in)
		last := ""
		if n := len(in.Messages); n > 0 {
			last, _ = in.Messages[n-1].Content.(string)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": last}}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 10},
		})
	})
}

func newStand(p policy.Policy) (*stand, error) {
	s := &stand{}
	s.external = httptest.NewServer(s.echo(true))
	s.local = httptest.NewServer(s.echo(false))
	set, err := models.Validate([]models.Model{
		{ID: "local", Zone: models.ZoneLocal, BaseURL: s.local.URL},
		{ID: "external", Zone: models.ZoneExternal, BaseURL: s.external.URL},
	}, false)
	if err != nil {
		return nil, err
	}
	reg := &models.Registry{}
	reg.Set(set)
	ch, err := check.New(p)
	if err != nil {
		return nil, err
	}
	st := store.NewMemory()
	s.gw = gateway.New(st, ch, reg, "admin", "hybrid", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.gw.ApplyPolicy(p); err != nil {
		return nil, err
	}
	var prefix string
	s.secret, prefix = store.NewSecret()
	if err := st.CreateKey(context.Background(), store.Key{ID: "k1", Name: "стенд", Prefix: prefix, Hash: store.HashSecret(s.secret), CreatedAt: time.Now()}); err != nil {
		return nil, err
	}
	s.srv = httptest.NewServer(s.gw.Handler())
	return s, nil
}

func (s *stand) close() {
	s.srv.Close()
	s.external.Close()
	s.local.Close()
}

func post(client *http.Client, url, token string, payload []byte) (*http.Response, []byte, error) {
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp, b, err
}

func chatBody(model, text string) []byte {
	b, _ := json.Marshal(map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": text}}})
	return b
}

// OverheadResult — задержка, которую шлюз добавляет к запросу.
type OverheadResult struct {
	KB      int     `json:"kb"`
	Direct  Latency `json:"direct"`
	Gateway Latency `json:"gateway"`
}

// Overhead сравнивает прямой запрос к учебной модели с запросом через шлюз.
// Разница — полная цена шлюза: проверка ключа, разбор, правила, журнал, второй переход по сети.
func Overhead(sizesKB []int, iterations int) ([]OverheadResult, error) {
	s, err := newStand(Policy())
	if err != nil {
		return nil, err
	}
	defer s.close()
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 8}}
	var out []OverheadResult
	for _, kb := range sizesKB {
		serial := 0
		run := func(url, token string) (Latency, error) {
			times := make([]time.Duration, 0, iterations)
			for i := 0; i < iterations+20; i++ {
				serial++
				payload := chatBody("external", cleanText(kb<<10, serial+kb*1000000))
				t := time.Now()
				resp, _, err := post(client, url, token, payload)
				if err != nil {
					return Latency{}, err
				}
				if resp.StatusCode != 200 {
					return Latency{}, fmt.Errorf("ответ %d", resp.StatusCode)
				}
				if i >= 20 { // первые запросы прогревают соединения
					times = append(times, time.Since(t))
				}
			}
			return summarize(times), nil
		}
		direct, err := run(s.external.URL+"/chat/completions", "")
		if err != nil {
			return nil, err
		}
		through, err := run(s.srv.URL+"/v1/chat/completions", s.secret)
		if err != nil {
			return nil, err
		}
		out = append(out, OverheadResult{KB: kb, Direct: direct, Gateway: through})
	}
	return out, nil
}

// MaskResult — итог сквозной проверки маскирования.
type MaskResult struct {
	Total int `json:"total"`
	// Masked — запросы, ушедшие во внешнюю модель с метками вместо значений.
	Masked int `json:"masked"`
	// Local — запросы, оставленные в локальной зоне.
	Local int `json:"local"`
	// Leaked — запросы, в которых внешняя модель получила исходное значение.
	Leaked int `json:"leaked"`
	// Restored — замаскированные запросы, в ответе на которые значение вернулось на место.
	Restored int `json:"restored"`
}

// Masking отправляет через шлюз запросы с персональными данными при действии
// «маскирование» и смотрит, что получила внешняя модель и что вернулось клиенту.
func Masking(cases []Case) (MaskResult, error) {
	p := Policy()
	p.Actions[rules.ClassPersonal] = policy.Mask
	s, err := newStand(p)
	if err != nil {
		return MaskResult{}, err
	}
	defer s.close()
	var res MaskResult
	for _, c := range cases {
		if c.Want != rules.ClassPersonal || c.Hard || c.Value == "" {
			continue
		}
		res.Total++
		s.mu.Lock()
		s.sent = ""
		s.mu.Unlock()
		resp, body, err := post(http.DefaultClient, s.srv.URL+"/v1/chat/completions", s.secret, chatBody("external", c.Text))
		if err != nil {
			return res, err
		}
		s.mu.Lock()
		sent := s.sent
		s.mu.Unlock()
		if strings.Contains(sent, c.Value) {
			res.Leaked++
		}
		switch resp.Header.Get("X-Uzel-Decision") {
		case "mask":
			res.Masked++
			var parsed struct {
				Choices []struct {
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
				} `json:"choices"`
			}
			if json.Unmarshal(body, &parsed) == nil && len(parsed.Choices) > 0 && parsed.Choices[0].Message.Content == c.Text {
				res.Restored++
			}
		case "local":
			res.Local++
		}
	}
	return res, nil
}

// DetectorKind — итог детектора по одному виду текста.
type DetectorKind struct {
	Kind     string `json:"kind"`
	Internal bool   `json:"internal"`
	Total    int    `json:"total"`
	// Flagged — тексты, которые детектор назвал внутренними.
	Flagged int `json:"flagged"`
	Errors  int `json:"errors"`
}

// DetectorResult — итог оценки детектора на настоящей локальной модели.
type DetectorResult struct {
	Model   string         `json:"model"`
	Kinds   []DetectorKind `json:"kinds"`
	Score   Score          `json:"score"`
	Errors  int            `json:"errors"`
	Latency Latency        `json:"latency"`
}

// Detector прогоняет набор текстов через детектор на модели по адресу baseURL.
// Сбой детектора шлюз считает срабатыванием, поэтому и здесь он засчитан так же.
func Detector(docs []Document, baseURL, model string, timeout time.Duration, parallel int, progress func(done, total int)) DetectorResult {
	m := models.Model{ID: model, Zone: models.ZoneLocal, BaseURL: baseURL}
	d := detect.New(detect.Config{Enabled: true, Model: model, TimeoutMS: int(timeout.Milliseconds()), MinChars: 1},
		func() (models.Model, bool) { return m, true }, &http.Client{})
	type answer struct {
		flagged, failed bool
		took            time.Duration
	}
	answers := make([]answer, len(docs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for w := 0; w < max(1, parallel); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				t := time.Now()
				internal, err := d.Internal(context.Background(), docs[i].Text)
				answers[i] = answer{flagged: internal || err != nil, failed: err != nil, took: time.Since(t)}
				mu.Lock()
				done++
				if progress != nil {
					progress(done, len(docs))
				}
				mu.Unlock()
			}
		}()
	}
	for i := range docs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	res := DetectorResult{Model: model}
	index := map[string]int{}
	var times []time.Duration
	for i, doc := range docs {
		a := answers[i]
		j, ok := index[doc.Kind]
		if !ok {
			j = len(res.Kinds)
			index[doc.Kind] = j
			res.Kinds = append(res.Kinds, DetectorKind{Kind: doc.Kind, Internal: doc.Internal})
		}
		k := &res.Kinds[j]
		k.Total++
		if a.failed {
			k.Errors++
			res.Errors++
		} else {
			times = append(times, a.took)
		}
		if a.flagged {
			k.Flagged++
		}
		switch {
		case doc.Internal && a.flagged:
			res.Score.TP++
		case doc.Internal:
			res.Score.FN++
			res.Score.Leaks++
		case a.flagged:
			res.Score.FP++
		}
		if doc.Internal {
			res.Score.Positives++
		} else {
			res.Score.Negatives++
		}
	}
	res.Latency = summarize(times)
	return res
}
