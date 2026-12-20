package store

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Этот файл описывает данные аналитики: отбор журнала, агрегаты, сеансы
// агента и оповещения. Реализации — analytics_postgres.go и analytics_memory.go.

// Filter — отбор записей журнала. Пустое поле условия не накладывает.
type Filter struct {
	// Период [From, To); нулевое время границу не задаёт.
	From, To time.Time
	Team     string
	Project  string
	KeyID    string
	Model    string
	Provider string
	Zone     string
	Decision string
	// Class — класс находки: остаются запросы хотя бы с одной такой находкой.
	Class string
	// Status — «ok» (меньше 400), «error» (от 400), «4xx», «5xx» или точный код.
	Status string
	// Tags — метки, которые должны совпасть все.
	Tags map[string]string
	// Query — начало идентификатора запроса.
	Query   string
	Session string
}

// rollupable сообщает, хватает ли для отбора почасовой свёртки.
func (f Filter) rollupable() bool {
	return f.Class == "" && f.Status == "" && len(f.Tags) == 0 && f.Query == "" && f.Session == ""
}

// statusRange переводит условие по статусу в границы [lo, hi).
func statusRange(s string) (lo, hi int, ok bool) {
	switch s {
	case "":
		return 0, 0, false
	case "ok":
		return 0, 400, true
	case "error":
		return 400, 1000, true
	case "4xx":
		return 400, 500, true
	case "5xx":
		return 500, 600, true
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, n + 1, true
	}
	// Неизвестное условие не должно молча показывать всё.
	return -1, -1, true
}

// RequestModel — модель, к которой запрос относится в аналитике: ответившая,
// а если до модели дело не дошло — запрошенная.
func RequestModel(r Request) string {
	if r.ModelUsed != "" {
		return r.ModelUsed
	}
	return r.ModelRequested
}

// Match сообщает, проходит ли запись отбор.
func (f Filter) Match(r Request) bool {
	if !f.From.IsZero() && r.Time.Before(f.From) {
		return false
	}
	if !f.To.IsZero() && !r.Time.Before(f.To) {
		return false
	}
	if lo, hi, ok := statusRange(f.Status); ok && (r.Status < lo || r.Status >= hi) {
		return false
	}
	if f.Class != "" {
		found := false
		for _, x := range r.Findings {
			if string(x.Class) == f.Class {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for k, v := range f.Tags {
		if r.Tags[k] != v {
			return false
		}
	}
	eq := func(want, got string) bool { return want == "" || want == got }
	return eq(f.Team, r.Team) && eq(f.Project, r.Project) && eq(f.KeyID, r.KeyID) && eq(f.Model, RequestModel(r)) &&
		eq(f.Provider, r.Provider) && eq(f.Zone, r.Zone) && eq(f.Decision, r.Decision) && eq(f.Session, r.Session) &&
		strings.HasPrefix(r.ID, f.Query)
}

// Cursor — место в выдаче, упорядоченной по убыванию (время, идентификатор).
// Нулевое значение — начало выдачи.
type Cursor struct {
	Time time.Time
	ID   string
}

// HistBounds — границы корзин гистограмм задержки в миллисекундах. Корзина i
// собирает значения из [HistBounds[i-1], HistBounds[i]), последняя — всё, что больше.
var HistBounds = []int{5, 10, 25, 50, 100, 150, 250, 400, 600, 800, 1000, 1500, 2500, 4000, 6000, 10000, 15000, 30000, 60000, 120000}

// HistSize — число корзин.
const HistSize = 21

// Hist — гистограмма задержек.
type Hist [HistSize]int64

// HistBucket возвращает номер корзины для значения. Совпадает с width_bucket в PostgreSQL.
func HistBucket(ms int) int {
	return sort.Search(len(HistBounds), func(i int) bool { return HistBounds[i] > ms })
}

// Quantile оценивает квантиль q (от 0 до 1) линейной интерполяцией внутри корзины.
func (h Hist) Quantile(q float64) float64 {
	var total int64
	for _, n := range h {
		total += n
	}
	if total == 0 {
		return 0
	}
	rank := q * float64(total)
	var seen float64
	for i, n := range h {
		if n == 0 {
			continue
		}
		if seen+float64(n) >= rank {
			lo, hi := 0.0, 0.0
			if i > 0 {
				lo = float64(HistBounds[i-1])
			}
			if i < len(HistBounds) {
				hi = float64(HistBounds[i])
			} else {
				hi = lo * 2
			}
			return lo + (hi-lo)*(rank-seen)/float64(n)
		}
		seen += float64(n)
	}
	return float64(HistBounds[len(HistBounds)-1])
}

// Agg — складываемые показатели группы запросов.
type Agg struct {
	Requests int64
	// Errors — сбои (статус от 500); Rejected — отказы клиенту (4xx), кроме блокировок политикой.
	Errors, Rejected    int64
	TokensIn, TokensOut int64
	Cost                float64
	// Решения шлюза.
	External, Masked, Local, Blocked int64
	// Fallbacks — ответила резервная модель; BreakerOpen — запрос встретил отключённую модель.
	Fallbacks, BreakerOpen int64
	// Answered — запросы, дошедшие до модели; Streams — потоковые с измеренным
	// временем до первого байта; Upstreamed — с измеренным временем модели.
	Answered, Streams, Upstreamed        int64
	DurationSum, TTFBSum, OverheadSum    int64
	WithFindings                         int64
	Secret, Personal, Internal, Docum    int64
	DurationHist, TTFBHist, OverheadHist Hist
}

// Observe учитывает один запрос. Правила совпадают с выражениями свёртки в PostgreSQL.
func (a *Agg) Observe(r Request) {
	a.Requests++
	if r.Status >= 500 {
		a.Errors++
	}
	if r.Status >= 400 && r.Status < 500 && r.Decision != "block" {
		a.Rejected++
	}
	a.TokensIn += int64(r.TokensIn)
	a.TokensOut += int64(r.TokensOut)
	a.Cost += r.Cost
	switch r.Decision {
	case "external":
		a.External++
	case "mask":
		a.Masked++
	case "local":
		a.Local++
	case "block":
		a.Blocked++
	}
	if r.Fallback {
		a.Fallbacks++
	}
	if r.BreakerOpen || r.Error == "circuit_open" {
		a.BreakerOpen++
	}
	if r.ModelUsed != "" {
		a.Answered++
		a.DurationSum += int64(r.DurationMS)
		a.DurationHist[HistBucket(r.DurationMS)]++
	}
	if r.Stream && r.TTFBMS > 0 {
		a.Streams++
		a.TTFBSum += int64(r.TTFBMS)
		a.TTFBHist[HistBucket(r.TTFBMS)]++
	}
	if r.UpstreamMS > 0 {
		over := max(r.DurationMS-r.UpstreamMS, 0)
		a.Upstreamed++
		a.OverheadSum += int64(over)
		a.OverheadHist[HistBucket(over)]++
	}
	if len(r.Findings) > 0 {
		a.WithFindings++
	}
	for _, f := range r.Findings {
		switch string(f.Class) {
		case "secret":
			a.Secret++
		case "personal":
			a.Personal++
		case "internal":
			a.Internal++
		case "document":
			a.Docum++
		}
	}
}

// Add прибавляет показатели другой группы.
func (a *Agg) Add(b Agg) {
	a.Requests += b.Requests
	a.Errors += b.Errors
	a.Rejected += b.Rejected
	a.TokensIn += b.TokensIn
	a.TokensOut += b.TokensOut
	a.Cost += b.Cost
	a.External += b.External
	a.Masked += b.Masked
	a.Local += b.Local
	a.Blocked += b.Blocked
	a.Fallbacks += b.Fallbacks
	a.BreakerOpen += b.BreakerOpen
	a.Answered += b.Answered
	a.Streams += b.Streams
	a.Upstreamed += b.Upstreamed
	a.DurationSum += b.DurationSum
	a.TTFBSum += b.TTFBSum
	a.OverheadSum += b.OverheadSum
	a.WithFindings += b.WithFindings
	a.Secret += b.Secret
	a.Personal += b.Personal
	a.Internal += b.Internal
	a.Docum += b.Docum
	for i := range a.DurationHist {
		a.DurationHist[i] += b.DurationHist[i]
		a.TTFBHist[i] += b.TTFBHist[i]
		a.OverheadHist[i] += b.OverheadHist[i]
	}
}

// Шаги агрегатов по времени.
const (
	StepHour = "hour"
	StepDay  = "day"
	StepWeek = "week"
)

// Разрезы агрегатов. Разрез по метке записывается как «tag:имя».
const (
	GroupTeam     = "team"
	GroupProject  = "project"
	GroupKey      = "key"
	GroupModel    = "model"
	GroupProvider = "provider"
	GroupDecision = "decision"
	GroupZone     = "zone"
	GroupTag      = "tag:"
)

// AggQuery — запрос агрегатов.
type AggQuery struct {
	Filter
	// Step — шаг по времени; пустая строка — без разбивки по времени.
	Step string
	// Group — разрез; пустая строка — без разреза.
	Group string
	// Raw заставляет считать по журналу, а не по почасовой свёртке:
	// нужно, когда границы периода не совпадают с границами часа.
	Raw bool
}

// UsesRollup сообщает, отвечает ли на запрос почасовая свёртка.
func (q AggQuery) UsesRollup() bool {
	return !q.Raw && q.rollupable() && !strings.HasPrefix(q.Group, GroupTag)
}

// AggRow — показатели одного отрезка времени и одного значения разреза.
type AggRow struct {
	Bucket time.Time
	Group  string
	// Label — отображаемое имя значения разреза (для ключа — его название).
	Label string
	Agg
}

// Bucket возвращает начало отрезка времени (по UTC), в который попадает t.
// Неделя начинается с понедельника, как в PostgreSQL.
func Bucket(t time.Time, step string) time.Time {
	t = t.UTC()
	switch step {
	case StepHour:
		return t.Truncate(time.Hour)
	case StepDay:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	case StepWeek:
		d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	}
	return time.Time{}
}

// groupOf возвращает значение разреза и его отображаемое имя.
func groupOf(r Request, group string) (value, label string) {
	switch group {
	case GroupTeam:
		return r.Team, ""
	case GroupProject:
		return r.Project, ""
	case GroupKey:
		return r.KeyID, r.KeyName
	case GroupModel:
		return RequestModel(r), ""
	case GroupProvider:
		return r.Provider, ""
	case GroupDecision:
		return r.Decision, ""
	case GroupZone:
		return r.Zone, ""
	}
	if k, ok := strings.CutPrefix(group, GroupTag); ok {
		return r.Tags[k], ""
	}
	return "", ""
}

// AgentSession — сеанс агента: запросы с одним значением заголовка X-Uzel-Session.
type AgentSession struct {
	ID        string    `json:"id"`
	Started   time.Time `json:"started"`
	Last      time.Time `json:"last"`
	Steps     int       `json:"steps"`
	Errors    int       `json:"errors"`
	TokensIn  int64     `json:"tokens_in"`
	TokensOut int64     `json:"tokens_out"`
	Cost      float64   `json:"cost"`
	// DurationMS — суммарное время шагов.
	DurationMS int64    `json:"duration_ms"`
	KeyName    string   `json:"key_name"`
	Team       string   `json:"team"`
	Project    string   `json:"project"`
	Models     []string `json:"models"`
	// Decision — самое строгое решение шлюза среди шагов.
	Decision string `json:"decision"`
}

var decisionRank = map[string]int{"external": 1, "mask": 2, "local": 3, "block": 4}
var decisionByRank = []string{"", "external", "mask", "local", "block"}

// Facet — значение для списка фильтра.
type Facet struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

// Facets — значения, встречавшиеся в журнале: наполняют списки фильтров.
type Facets struct {
	Teams     []string `json:"teams"`
	Projects  []string `json:"projects"`
	Keys      []Facet  `json:"keys"`
	Models    []string `json:"models"`
	Providers []string `json:"providers"`
	TagKeys   []string `json:"tag_keys"`
}

// Виды правил оповещений.
const (
	AlertSpend      = "spend"       // расход за день или месяц выше порога, руб.
	AlertBudget     = "budget"      // бюджет израсходован на N %
	AlertErrorRate  = "error_rate"  // доля ошибок модели за окно выше порога, %
	AlertBlockSpike = "block_spike" // блокировок за окно не меньше порога
)

// Состояния доставки оповещения на веб-хук.
const (
	DeliveryNone      = "none" // только в панель
	DeliveryPending   = "pending"
	DeliveryDelivered = "delivered"
	DeliveryFailed    = "failed"
)

// AlertRule — правило оповещения.
type AlertRule struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	// Team ограничивает правило данными одной команды. У правил руководителя
	// команды поле заполняется его командой.
	Team string `json:"team"`
	// Scope и Subject — область расхода (как у бюджета), Period — day или month.
	Scope   string `json:"scope,omitempty"`
	Subject string `json:"subject,omitempty"`
	Period  string `json:"period,omitempty"`
	// Model — модель для доли ошибок; пустая строка — каждая модель отдельно.
	Model     string  `json:"model,omitempty"`
	Threshold float64 `json:"threshold"`
	// WindowMin — окно наблюдения в минутах; MinRequests — меньше запросов в окне не оценивается.
	WindowMin   int `json:"window_min,omitempty"`
	MinRequests int `json:"min_requests,omitempty"`
	// CooldownMin — пауза между повторными срабатываниями правил с окном.
	CooldownMin int    `json:"cooldown_min,omitempty"`
	WebhookURL  string `json:"webhook_url,omitempty"`
	// WebhookSecret — ключ подписи; в ответах API не возвращается.
	WebhookSecret string    `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	CreatedBy     string    `json:"created_by"`
}

// AlertEvent — срабатывание правила. Содержит только числа и названия.
type AlertEvent struct {
	ID        string    `json:"id"`
	RuleID    string    `json:"rule_id"`
	RuleName  string    `json:"rule_name"`
	Kind      string    `json:"kind"`
	Team      string    `json:"team"`
	FiredAt   time.Time `json:"fired_at"`
	Subject   string    `json:"subject"`
	Value     float64   `json:"value"`
	Threshold float64   `json:"threshold"`
	Message   string    `json:"message"`
	// DedupKey одинаков у срабатываний одного правила за один период.
	DedupKey    string     `json:"-"`
	Delivery    string     `json:"delivery"`
	Attempts    int        `json:"attempts"`
	NextAttempt *time.Time `json:"next_attempt,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
}

// Analytics — часть хранилища для аналитики и оповещений.
type Analytics interface {
	// Journal возвращает страницу журнала после курсора, от новых записей к старым.
	Journal(ctx context.Context, f Filter, after Cursor, limit int) ([]Request, error)
	// Aggregate возвращает показатели по отрезкам времени и значениям разреза.
	Aggregate(ctx context.Context, q AggQuery) ([]AggRow, error)
	// AgentSessions возвращает страницу сеансов, от недавних к давним. Курсор —
	// время последнего шага и идентификатор сеанса.
	AgentSessions(ctx context.Context, f Filter, after Cursor, limit int) ([]AgentSession, error)
	Facets(ctx context.Context, from time.Time, team string) (Facets, error)

	// RefreshRollup пересчитывает почасовую свёртку за часы [from, to).
	RefreshRollup(ctx context.Context, from, to time.Time) error
	// RollupThrough возвращает час, до которого свёртка построена; нулевое время — ещё не строилась.
	RollupThrough(ctx context.Context) (time.Time, error)
	SetRollupThrough(ctx context.Context, t time.Time) error
	// FirstRequestTime возвращает время самой ранней записи журнала.
	FirstRequestTime(ctx context.Context) (time.Time, error)
	// TryLead пробует стать ведущим экземпляром для фоновой работы name.
	// Ведущий один на все экземпляры; alive сообщает, сохранилось ли ведение.
	TryLead(ctx context.Context, name string) (lead Lead, ok bool, err error)

	CreateAlertRule(ctx context.Context, r AlertRule) error
	UpdateAlertRule(ctx context.Context, r AlertRule) error
	DeleteAlertRule(ctx context.Context, id string) error
	AlertRuleByID(ctx context.Context, id string) (AlertRule, error)
	ListAlertRules(ctx context.Context) ([]AlertRule, error)
	// InsertAlertEvent записывает срабатывание; false — срабатывание с таким
	// DedupKey уже записано.
	InsertAlertEvent(ctx context.Context, e AlertEvent) (bool, error)
	// ListAlertEvents возвращает страницу истории; непустая team оставляет срабатывания одной команды.
	ListAlertEvents(ctx context.Context, team, ruleID string, after Cursor, limit int) ([]AlertEvent, error)
	// PendingAlertEvents возвращает срабатывания, которые пора доставлять.
	PendingAlertEvents(ctx context.Context, now time.Time, limit int) ([]AlertEvent, error)
	// SaveDelivery сохраняет состояние доставки срабатывания.
	SaveDelivery(ctx context.Context, e AlertEvent) error
}

// Lead — ведение фоновой работы одним экземпляром.
type Lead interface {
	// Alive сообщает, что ведение не потеряно (соединение с базой живо).
	Alive(ctx context.Context) bool
	Release()
}

func tagsJSON(tags map[string]string) string {
	if len(tags) == 0 {
		return "{}"
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func pageLimit(limit, def, most int) int {
	if limit <= 0 {
		return def
	}
	return min(limit, most)
}
