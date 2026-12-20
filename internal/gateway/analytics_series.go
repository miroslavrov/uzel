package gateway

import (
	"encoding/csv"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/analytics"
	"github.com/miroslavrov/uzel/internal/store"
)

// seriesQuery читает запрос агрегатов. Без периода берутся последние 30 дней.
func seriesQuery(r *http.Request) (store.AggQuery, error) {
	f, err := parseFilter(r)
	if err != nil {
		return store.AggQuery{}, err
	}
	p := r.URL.Query()
	q := store.AggQuery{Filter: f, Step: p.Get("step"), Group: p.Get("group")}
	if q.To.IsZero() {
		q.To = time.Now().UTC()
	}
	if q.From.IsZero() {
		q.From = q.To.Add(-30 * 24 * time.Hour)
	}
	if q.To.Sub(q.From) > maxPeriod {
		return q, errors.New("период не может быть длиннее 400 дней")
	}
	switch q.Step {
	case "", store.StepDay, store.StepWeek:
	case store.StepHour:
		// Почасовой ряд длиннее двух месяцев панели не нужен, а весит много.
		if q.To.Sub(q.From) > 62*24*time.Hour {
			q.Step = store.StepDay
		}
	default:
		return q, errors.New("параметр step: hour, day или week")
	}
	switch q.Group {
	case "", store.GroupTeam, store.GroupProject, store.GroupKey, store.GroupModel, store.GroupProvider, store.GroupDecision, store.GroupZone:
	default:
		if k, ok := strings.CutPrefix(q.Group, store.GroupTag); !ok || k == "" {
			return q, errors.New("параметр group: team, project, key, model, provider, decision, zone или tag:имя")
		}
	}
	if q.UsesRollup() {
		// Свёртка почасовая: период расширяется до целых часов.
		q.From = q.From.Truncate(time.Hour)
		if t := q.To.Truncate(time.Hour); !t.Equal(q.To) {
			q.To = t.Add(time.Hour)
		}
	}
	return q, nil
}

func (g *Gateway) series(r *http.Request) (analytics.Series, error, bool) {
	q, err := seriesQuery(r)
	if err != nil {
		return analytics.Series{}, err, true
	}
	p := r.URL.Query()
	top, _ := strconv.Atoi(p.Get("top"))
	if top <= 0 || top > 100 {
		top = 8
	}
	rows, err := g.Store.Aggregate(r.Context(), q)
	if err != nil {
		return analytics.Series{}, err, false
	}
	s := analytics.Build(q, rows, top, p.Get("order"))
	if p.Get("compare") != "" {
		prev := q
		prev.From, prev.To = q.From.Add(-q.To.Sub(q.From)), q.From
		rows, err := g.Store.Aggregate(r.Context(), prev)
		if err != nil {
			return s, err, false
		}
		// У прошлого периода разрез не нужен: сравниваются итог и общий ряд.
		prev.Group = ""
		merged := map[time.Time]store.Agg{}
		for _, row := range rows {
			a := merged[row.Bucket]
			a.Add(row.Agg)
			merged[row.Bucket] = a
		}
		flat := make([]store.AggRow, 0, len(merged))
		for t, a := range merged {
			flat = append(flat, store.AggRow{Bucket: t, Agg: a})
		}
		sort.Slice(flat, func(i, j int) bool { return flat[i].Bucket.Before(flat[j].Bucket) })
		ps := analytics.Build(prev, flat, 0, "")
		s.Previous = &ps
	}
	return s, nil, false
}

// analyticsSeries отдаёт показатели за период по шагам времени и значениям разреза.
func (g *Gateway) analyticsSeries(w http.ResponseWriter, r *http.Request) {
	s, err, bad := g.series(r)
	switch {
	case bad:
		writeError(w, 400, "invalid_request", err.Error())
	case err != nil:
		g.storageError(w, err)
	default:
		writeJSON(w, 200, s)
	}
}

func (g *Gateway) analyticsFacets(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 400 {
		days = 90
	}
	f, err := g.Store.Facets(r.Context(), time.Now().UTC().AddDate(0, 0, -days), teamOf(actor(r)))
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, f)
}

// csvStart готовит ответ к потоковой выгрузке. Метка порядка байтов нужна,
// чтобы табличные редакторы прочитали русские заголовки.
func csvStart(w http.ResponseWriter, name string) *csv.Writer {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	w.Write([]byte("\xEF\xBB\xBF"))
	return csv.NewWriter(w)
}

// cell обезвреживает значение, которое табличный редактор принял бы за формулу.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// journalCSV выгружает журнал с тем же отбором, что и страница журнала.
// Записи читаются и отдаются страницами: в памяти не больше одной страницы.
func (g *Gateway) journalCSV(w http.ResponseWriter, r *http.Request) {
	f, err := parseFilter(r)
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	const size = 1000
	first, err := g.Store.Journal(r.Context(), f, store.Cursor{}, size)
	if err != nil {
		g.storageError(w, err)
		return
	}
	out := csvStart(w, "uzel-journal-"+time.Now().UTC().Format("20060102-150405")+".csv")
	out.Write([]string{"Время (UTC)", "Запрос", "Сеанс", "Ключ", "Владелец", "Команда", "Проект", "Вход", "Запрошенная модель", "Модель", "Поставщик",
		"Зона", "Решение", "Причина", "Классы находок", "Статус", "Ошибка", "Токены на входе", "Токены на выходе", "Стоимость, руб.",
		"Длительность, мс", "До первого байта, мс", "Ожидание модели, мс", "Поток", "Резервная модель", "Метки"})
	flusher, _ := w.(http.Flusher)
	for list := first; ; {
		for _, x := range list {
			classes := map[string]bool{}
			for _, fd := range x.Findings {
				classes[string(fd.Class)] = true
			}
			tags := make([]string, 0, len(x.Tags))
			for k, v := range x.Tags {
				tags = append(tags, k+"="+v)
			}
			sort.Strings(tags)
			out.Write([]string{x.Time.UTC().Format("2006-01-02 15:04:05.000"), x.ID, cell(x.Session), cell(x.KeyName), cell(x.Owner), cell(x.Team), cell(x.Project),
				x.API, cell(x.ModelRequested), cell(x.ModelUsed), cell(x.Provider), x.Zone, x.Decision, cell(x.Reason), strings.Join(sortedKeys(classes), " "),
				strconv.Itoa(x.Status), x.Error, strconv.Itoa(x.TokensIn), strconv.Itoa(x.TokensOut), num(x.Cost),
				strconv.Itoa(x.DurationMS), strconv.Itoa(x.TTFBMS), strconv.Itoa(x.UpstreamMS), yesNo(x.Stream), yesNo(x.Fallback), cell(strings.Join(tags, "; "))})
		}
		out.Flush()
		if flusher != nil {
			flusher.Flush()
		}
		if len(list) < size || out.Error() != nil || r.Context().Err() != nil {
			return
		}
		last := list[len(list)-1]
		if list, err = g.Store.Journal(r.Context(), f, store.Cursor{Time: last.Time, ID: last.ID}, size); err != nil {
			// Ответ уже начат: остаётся оборвать его, чтобы клиент не принял файл за полный.
			g.Log.Error("выгрузка журнала", "err", err)
			panic(http.ErrAbortHandler)
		}
	}
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func yesNo(v bool) string {
	if v {
		return "да"
	}
	return "нет"
}

// analyticsCSV выгружает те же агрегаты, что и analyticsSeries, по строке на
// отрезок времени и значение разреза.
func (g *Gateway) analyticsCSV(w http.ResponseWriter, r *http.Request) {
	s, err, bad := g.series(r)
	if bad {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	out := csvStart(w, "uzel-analytics-"+time.Now().UTC().Format("20060102-150405")+".csv")
	out.Write([]string{"Период (UTC)", "Разрез", "Запросы", "Токены на входе", "Токены на выходе", "Стоимость, руб.", "Сбои", "Отказы", "Доля сбоев",
		"Наружу", "Замаскировано", "Локально", "Заблокировано", "Резервные переходы", "Отключения моделей",
		"p50, мс", "p95, мс", "p99, мс", "До первого байта p50, мс", "До первого байта p95, мс", "Задержка шлюза p50, мс", "Задержка шлюза p95, мс",
		"Запросы с находками", "Секреты", "Персональные данные", "Внутренние сведения", "Документы"})
	labels := map[string]string{}
	for _, gr := range s.Groups {
		labels[gr.Key] = gr.Key
		if gr.Label != "" {
			labels[gr.Key] = gr.Label
		}
	}
	row := func(period, group string, m analytics.Metrics) {
		i := func(v int64) string { return strconv.FormatInt(v, 10) }
		out.Write([]string{period, cell(group), i(m.Requests), i(m.TokensIn), i(m.TokensOut), num(m.Cost), i(m.Errors), i(m.Rejected), num(m.ErrorRate),
			i(m.External), i(m.Masked), i(m.Local), i(m.Blocked), i(m.Fallbacks), i(m.BreakerOpen),
			num(m.P50), num(m.P95), num(m.P99), num(m.TTFBP50), num(m.TTFBP95), num(m.OverheadP50), num(m.OverheadP95),
			i(m.WithFindings), i(m.Findings["secret"]), i(m.Findings["personal"]), i(m.Findings["internal"]), i(m.Findings["document"])})
	}
	flusher, _ := w.(http.Flusher)
	switch {
	case s.Step != "":
		for n, p := range s.Points {
			row(p.T.Format("2006-01-02 15:04"), labels[p.Group], p.Metrics)
			if n%500 == 499 {
				out.Flush()
				if flusher != nil {
					flusher.Flush()
				}
			}
		}
	case s.Group != "":
		for _, gr := range s.Groups {
			row("весь период", labels[gr.Key], gr.Metrics)
		}
	}
	row("итого", "", s.Total)
	out.Flush()
}
