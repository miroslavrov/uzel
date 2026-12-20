package analytics

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Заголовки веб-хука.
const (
	HeaderSignature = "X-Uzel-Signature"
	HeaderTimestamp = "X-Uzel-Timestamp"
	HeaderEvent     = "X-Uzel-Event"
)

// Sign подписывает тело веб-хука: HMAC-SHA256 от «время.тело» на ключе правила.
// Время входит в подпись, чтобы перехваченный запрос нельзя было повторить позже.
func Sign(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte{'.'})
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Verify проверяет подпись веб-хука. Пригодится получателю.
func Verify(secret string, timestamp int64, body []byte, signature string) bool {
	return hmac.Equal([]byte(Sign(secret, timestamp, body)), []byte(signature))
}

// CheckWebhookURL проверяет адрес веб-хука по перечню разрешённых.
func (e *Engine) CheckWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("адрес веб-хука: нужен адрес вида https://узел/путь")
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	if !e.allow.Allowed(net.JoinHostPort(u.Hostname(), port)) {
		return fmt.Errorf("адрес веб-хука %s не входит в перечень разрешённых (alerts.webhook_hosts)", u.Host)
	}
	return nil
}

// WebhooksEnabled сообщает, разрешён ли хоть один адрес веб-хуков.
func (e *Engine) WebhooksEnabled() bool { return len(e.cfg.WebhookHosts) > 0 }

// backoff — пауза перед повторной доставкой: 15 с, 1 мин, 4 мин, 16 мин, не больше часа.
func backoff(attempt int) time.Duration {
	d := 15 * time.Second << (2 * (attempt - 1))
	if d > time.Hour || d <= 0 {
		d = time.Hour
	}
	return d
}

type payload struct {
	ID        string    `json:"id"`
	RuleID    string    `json:"rule_id"`
	Rule      string    `json:"rule"`
	Kind      string    `json:"kind"`
	Team      string    `json:"team,omitempty"`
	FiredAt   time.Time `json:"fired_at"`
	Subject   string    `json:"subject,omitempty"`
	Value     float64   `json:"value"`
	Threshold float64   `json:"threshold"`
	Message   string    `json:"message"`
	Attempt   int       `json:"attempt"`
}

// Deliver доставляет на веб-хуки срабатывания, которым пришло время.
// Состояние доставки хранится в базе, поэтому повторы переживают перезапуск.
func (e *Engine) Deliver(ctx context.Context) error {
	now := e.Now().UTC()
	pending, err := e.Store.PendingAlertEvents(ctx, now, 50)
	if err != nil {
		return err
	}
	for _, ev := range pending {
		ev.Attempts++
		err := e.send(ctx, ev)
		switch {
		case err == nil:
			ev.Delivery, ev.DeliveredAt, ev.NextAttempt, ev.LastError = store.DeliveryDelivered, &now, nil, ""
		case errors.Is(err, errPermanent) || ev.Attempts >= e.cfg.WebhookAttempts:
			ev.Delivery, ev.NextAttempt, ev.LastError = store.DeliveryFailed, nil, clip(err.Error())
			e.Log.Warn("оповещения: веб-хук не доставлен", "event", ev.ID, "attempts", ev.Attempts, "err", err)
		default:
			next := now.Add(e.Backoff(ev.Attempts))
			ev.NextAttempt, ev.LastError = &next, clip(err.Error())
		}
		if err := e.Store.SaveDelivery(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

// errPermanent — сбой, при котором повторять доставку бессмысленно.
var errPermanent = errors.New("доставка невозможна")

func clip(s string) string {
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}

func (e *Engine) send(ctx context.Context, ev store.AlertEvent) error {
	rule, err := e.Store.AlertRuleByID(ctx, ev.RuleID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: правило удалено", errPermanent)
	}
	if err != nil {
		return err
	}
	if rule.WebhookURL == "" {
		return fmt.Errorf("%w: у правила больше нет веб-хука", errPermanent)
	}
	return e.Post(ctx, rule, ev)
}

// Post отправляет одно срабатывание на веб-хук правила.
func (e *Engine) Post(ctx context.Context, rule store.AlertRule, ev store.AlertEvent) error {
	// Перечень разрешённых адресов мог измениться после создания правила.
	if err := e.CheckWebhookURL(rule.WebhookURL); err != nil {
		return fmt.Errorf("%w: %v", errPermanent, err)
	}
	body, err := json.Marshal(payload{ID: ev.ID, RuleID: ev.RuleID, Rule: ev.RuleName, Kind: ev.Kind, Team: ev.Team, FiredAt: ev.FiredAt,
		Subject: ev.Subject, Value: ev.Value, Threshold: ev.Threshold, Message: ev.Message, Attempt: ev.Attempts})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rule.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", errPermanent, err)
	}
	ts := e.Now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "uzel-alerts")
	req.Header.Set(HeaderEvent, ev.ID)
	req.Header.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	req.Header.Set(HeaderSignature, Sign(rule.WebhookSecret, ts, body))
	// Переадресация не выполняется: она увела бы запрос на непроверенный адрес.
	client := *e.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("получатель ответил %d", resp.StatusCode)
	}
	return nil
}
