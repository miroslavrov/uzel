// Package metrics — показатели шлюза в формате Prometheus.
//
// Метки показателей принимают значения только из конечных наборов (модель
// из настроек, решение, зона), поэтому число рядов ограничено. Ключи,
// владельцы и содержимое запросов в показатели не попадают.
package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Set — показатели одного экземпляра шлюза.
type Set struct {
	reg *prometheus.Registry

	// Requests — завершённые запросы к моделям.
	Requests *prometheus.CounterVec
	// Duration — полное время запроса.
	Duration *prometheus.HistogramVec
	// Check — время проверки запроса правилами и детектором.
	Check prometheus.Histogram
	// Active — запросы в работе.
	Active prometheus.Gauge
	// Rejections — отказы по пределу запросов и бюджету.
	Rejections *prometheus.CounterVec
	// Upstream — обращения к моделям по итогам.
	Upstream *prometheus.CounterVec
	// UpstreamDuration — время до ответа модели (до заголовков).
	UpstreamDuration *prometheus.HistogramVec
	// Breaker — состояние предохранителя: 0 замкнут, 1 разомкнут, 2 пробный запрос.
	Breaker *prometheus.GaugeVec
	// Journal — записи журнала по итогам.
	Journal *prometheus.CounterVec
	// RedisErrors — сбои обращения к Redis.
	RedisErrors prometheus.Counter
	// Logins — попытки входа в панель по итогам.
	Logins *prometheus.CounterVec
	// Panics — перехваченные аварии обработчиков.
	Panics prometheus.Counter
}

// New создаёт показатели в отдельном реестре.
func New() *Set {
	reg := prometheus.NewRegistry()
	s := &Set{
		reg: reg,
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "uzel_requests_total", Help: "Завершённые запросы к моделям.",
		}, []string{"api", "decision", "zone", "status"}),
		Duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "uzel_request_duration_seconds", Help: "Полное время запроса.",
			Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300},
		}, []string{"zone"}),
		Check: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "uzel_check_duration_seconds", Help: "Время проверки запроса правилами и детектором.",
			Buckets: []float64{0.0005, 0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 2.5, 5, 10},
		}),
		Active: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "uzel_active_requests", Help: "Запросы в работе.",
		}),
		Rejections: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "uzel_rejections_total", Help: "Отказы по пределу запросов и бюджету.",
		}, []string{"reason"}),
		Upstream: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "uzel_upstream_attempts_total", Help: "Обращения к моделям: ok, error, breaker_open.",
		}, []string{"model", "result"}),
		UpstreamDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "uzel_upstream_response_seconds", Help: "Время до ответа модели.",
			Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300},
		}, []string{"model"}),
		Breaker: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "uzel_breaker_state", Help: "Предохранитель модели: 0 замкнут, 1 разомкнут, 2 пробный запрос.",
		}, []string{"model"}),
		Journal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "uzel_journal_records_total", Help: "Записи журнала: written, direct, lost; retry — повторы пачек.",
		}, []string{"result"}),
		RedisErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "uzel_redis_errors_total", Help: "Сбои обращения к Redis.",
		}),
		Logins: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "uzel_admin_logins_total", Help: "Попытки входа в панель: ok, failed.",
		}, []string{"result"}),
		Panics: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "uzel_panics_total", Help: "Перехваченные аварии обработчиков.",
		}),
	}
	reg.MustRegister(s.Requests, s.Duration, s.Check, s.Active, s.Rejections, s.Upstream, s.UpstreamDuration,
		s.Breaker, s.Journal, s.RedisErrors, s.Logins, s.Panics,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return s
}

// QueueDepth добавляет показатель длины очереди журнала.
func (s *Set) QueueDepth(depth func() int) {
	s.reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "uzel_journal_queue", Help: "Записи журнала в очереди.",
	}, func() float64 { return float64(depth()) }))
}

// Handler отдаёт показатели.
func (s *Set) Handler() http.Handler {
	return promhttp.HandlerFor(s.reg, promhttp.HandlerOpts{})
}
