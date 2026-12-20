// Package analytics — показатели шлюза за период, фоновая свёртка журнала
// и оповещения. Содержание запросов и ответов сюда не попадает: пакет
// работает только с записями журнала.
package analytics

import (
	"math"
	"sort"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Metrics — показатели группы запросов в виде, который отдаёт API.
type Metrics struct {
	Requests  int64   `json:"requests"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	// Errors — сбои (статус от 500), Rejected — отказы клиенту, кроме блокировок политикой.
	Errors    int64   `json:"errors"`
	Rejected  int64   `json:"rejected"`
	ErrorRate float64 `json:"error_rate"`

	External     int64   `json:"external"`
	Masked       int64   `json:"masked"`
	Local        int64   `json:"local"`
	Blocked      int64   `json:"blocked"`
	MaskedShare  float64 `json:"masked_share"`
	BlockedShare float64 `json:"blocked_share"`

	Fallbacks   int64 `json:"fallbacks"`
	BreakerOpen int64 `json:"breaker_open"`

	// Задержка ответа целиком, мс: по запросам, дошедшим до модели.
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Avg float64 `json:"avg"`
	// Время до первого байта потоковых ответов, мс.
	Streams int64   `json:"streams"`
	TTFBP50 float64 `json:"ttfb_p50"`
	TTFBP95 float64 `json:"ttfb_p95"`
	TTFBAvg float64 `json:"ttfb_avg"`
	// Задержка, добавленная шлюзом: всё время запроса за вычетом ожидания модели, мс.
	OverheadP50 float64 `json:"overhead_p50"`
	OverheadP95 float64 `json:"overhead_p95"`
	OverheadAvg float64 `json:"overhead_avg"`

	// WithFindings — запросов хотя бы с одной находкой; Findings — число находок по классам.
	WithFindings int64            `json:"with_findings"`
	Findings     map[string]int64 `json:"findings"`
}

func ratio(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return round(float64(a) / float64(b))
}

// round оставляет четыре знака: больше панели не нужно.
func round(v float64) float64 { return math.Round(v*1e4) / 1e4 }

// FromAgg переводит складываемые показатели в отдаваемые.
func FromAgg(a store.Agg) Metrics {
	ms := func(v float64) float64 { return math.Round(v*10) / 10 }
	avg := func(sum, n int64) float64 {
		if n == 0 {
			return 0
		}
		return ms(float64(sum) / float64(n))
	}
	return Metrics{
		Requests: a.Requests, TokensIn: a.TokensIn, TokensOut: a.TokensOut, Cost: math.Round(a.Cost*1e6) / 1e6,
		Errors: a.Errors, Rejected: a.Rejected, ErrorRate: ratio(a.Errors, a.Requests),
		External: a.External, Masked: a.Masked, Local: a.Local, Blocked: a.Blocked,
		MaskedShare: ratio(a.Masked, a.Requests), BlockedShare: ratio(a.Blocked, a.Requests),
		Fallbacks: a.Fallbacks, BreakerOpen: a.BreakerOpen,
		P50: ms(a.DurationHist.Quantile(0.5)), P95: ms(a.DurationHist.Quantile(0.95)), P99: ms(a.DurationHist.Quantile(0.99)),
		Avg:     avg(a.DurationSum, a.Answered),
		Streams: a.Streams, TTFBP50: ms(a.TTFBHist.Quantile(0.5)), TTFBP95: ms(a.TTFBHist.Quantile(0.95)), TTFBAvg: avg(a.TTFBSum, a.Streams),
		OverheadP50: ms(a.OverheadHist.Quantile(0.5)), OverheadP95: ms(a.OverheadHist.Quantile(0.95)), OverheadAvg: avg(a.OverheadSum, a.Upstreamed),
		WithFindings: a.WithFindings,
		Findings:     map[string]int64{"secret": a.Secret, "personal": a.Personal, "internal": a.Internal, "document": a.Docum},
	}
}

// OtherGroup — значение разреза, в которое складываются группы за пределами первых.
const OtherGroup = "__other__"

// Group — значение разреза с показателями за весь период.
type Group struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Metrics
}

// Point — показатели значения разреза за один отрезок времени.
type Point struct {
	T     time.Time `json:"t"`
	Group string    `json:"group"`
	Metrics
}

// Series — ответ на запрос агрегатов.
type Series struct {
	Step  string    `json:"step"`
	Group string    `json:"group"`
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	// Source — откуда посчитано: rollup (почасовая свёртка) или journal.
	Source string `json:"source"`
	// Buckets — начала всех отрезков периода, включая пустые.
	Buckets []time.Time `json:"buckets"`
	Total   Metrics     `json:"total"`
	Groups  []Group     `json:"groups"`
	Points  []Point     `json:"points"`
	// Previous — тот же запрос за предыдущий период той же длины.
	Previous *Series `json:"previous,omitempty"`
}

// Order — показатель, по которому выбираются первые группы.
func order(a store.Agg, by string) float64 {
	switch by {
	case "cost":
		return a.Cost
	case "tokens":
		return float64(a.TokensIn + a.TokensOut)
	case "errors":
		return float64(a.Errors)
	case "blocked":
		return float64(a.Blocked)
	}
	return float64(a.Requests)
}

// Build собирает ответ из строк хранилища: считает итог, оставляет top первых
// групп по показателю by, остальные складывает в одну. Складываются
// гистограммы, поэтому процентили объединённой группы остаются верными.
func Build(q store.AggQuery, rows []store.AggRow, top int, by string) Series {
	s := Series{Step: q.Step, Group: q.Group, From: q.From, To: q.To, Source: "journal", Buckets: []time.Time{}, Groups: []Group{}, Points: []Point{}}
	if q.UsesRollup() {
		s.Source = "rollup"
	}
	if q.Step != "" {
		for t := store.Bucket(q.From, q.Step); t.Before(q.To); t = next(t, q.Step) {
			s.Buckets = append(s.Buckets, t)
		}
	}
	var total store.Agg
	groups := map[string]*store.AggRow{}
	for _, r := range rows {
		total.Add(r.Agg)
		g := groups[r.Group]
		if g == nil {
			g = &store.AggRow{Group: r.Group}
			groups[r.Group] = g
		}
		g.Label = max(g.Label, r.Label)
		g.Add(r.Agg)
	}
	s.Total = FromAgg(total)
	if q.Group == "" {
		for _, r := range rows {
			if q.Step != "" {
				s.Points = append(s.Points, Point{T: r.Bucket, Metrics: FromAgg(r.Agg)})
			}
		}
		return s
	}
	list := make([]*store.AggRow, 0, len(groups))
	for _, g := range groups {
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool {
		if a, b := order(list[i].Agg, by), order(list[j].Agg, by); a != b {
			return a > b
		}
		return list[i].Group < list[j].Group
	})
	keep := map[string]bool{}
	var other store.Agg
	for i, g := range list {
		if top > 0 && i >= top {
			other.Add(g.Agg)
			continue
		}
		keep[g.Group] = true
		s.Groups = append(s.Groups, Group{Key: g.Group, Label: g.Label, Metrics: FromAgg(g.Agg)})
	}
	if other.Requests > 0 {
		s.Groups = append(s.Groups, Group{Key: OtherGroup, Label: "Прочие", Metrics: FromAgg(other)})
	}
	if q.Step == "" {
		return s
	}
	rest := map[time.Time]*store.Agg{}
	for _, r := range rows {
		if keep[r.Group] {
			s.Points = append(s.Points, Point{T: r.Bucket, Group: r.Group, Metrics: FromAgg(r.Agg)})
			continue
		}
		if rest[r.Bucket] == nil {
			rest[r.Bucket] = &store.Agg{}
		}
		rest[r.Bucket].Add(r.Agg)
	}
	for t, a := range rest {
		s.Points = append(s.Points, Point{T: t, Group: OtherGroup, Metrics: FromAgg(*a)})
	}
	sort.SliceStable(s.Points, func(i, j int) bool { return s.Points[i].T.Before(s.Points[j].T) })
	return s
}

func next(t time.Time, step string) time.Time {
	switch step {
	case store.StepWeek:
		return t.AddDate(0, 0, 7)
	case store.StepDay:
		return t.AddDate(0, 0, 1)
	}
	return t.Add(time.Hour)
}
