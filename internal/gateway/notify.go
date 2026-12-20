package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Уведомления в панели. В тексте уведомлений нет содержимого запросов и
// ответов: только названия ключей, суммы и причины словами.

const noticeChannel = "notices"

// hub раздаёт сигнал «у пользователя новое уведомление» открытым панелям
// этого экземпляра.
type hub struct {
	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
}

func (h *hub) subscribe(userID string) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[string]map[chan struct{}]struct{}{}
	}
	if h.subs[userID] == nil {
		h.subs[userID] = map[chan struct{}]struct{}{}
	}
	h.subs[userID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[userID], ch)
		if len(h.subs[userID]) == 0 {
			delete(h.subs, userID)
		}
		h.mu.Unlock()
	}
}

func (h *hub) signal(userID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[userID] {
		select {
		case ch <- struct{}{}:
		default: // сигнал уже ждёт получателя
		}
	}
}

// notify создаёт уведомление и будит открытые панели пользователя на всех
// экземплярах. dedupe не даёт создать одно и то же уведомление дважды.
// Сбой уведомления основному действию не мешает.
func (g *Gateway) notify(ctx context.Context, userID, kind, title, body, link, dedupe string) {
	if userID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	created, err := g.Store.AddNotice(ctx, store.Notice{ID: store.NewID(), UserID: userID, Time: time.Now(), Kind: kind, Title: title, Body: body, Link: link, Dedupe: dedupe})
	if err != nil {
		g.Log.Warn("уведомление не создано", "err", err, "kind", kind)
		return
	}
	if !created {
		return
	}
	g.cab.hub.signal(userID)
	if g.Bus != nil {
		if err := g.Bus.Publish(ctx, noticeChannel, userID); err != nil {
			g.Log.Warn("сигнал об уведомлении не разослан", "err", err)
		}
	}
}

func (g *Gateway) noticeList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	var before time.Time
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, 400, "invalid_request", "before: время в формате RFC 3339")
			return
		}
		before = t
	}
	u := actor(r)
	list, err := g.Store.ListNotices(r.Context(), u.ID, limit, before)
	if err != nil {
		g.storageError(w, err)
		return
	}
	unread, err := g.Store.UnreadNotices(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"notices": list, "unread": unread})
}

// noticeRead отмечает прочитанными свои уведомления: перечисленные или все.
// Чужие идентификаторы ничего не меняют.
func (g *Gateway) noticeRead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.All && len(in.IDs) == 0 {
		writeError(w, 400, "invalid_request", "укажите уведомления (ids) или all")
		return
	}
	if in.All {
		in.IDs = nil
	}
	u := actor(r)
	if err := g.Store.ReadNotices(r.Context(), u.ID, in.IDs, time.Now()); err != nil {
		g.storageError(w, err)
		return
	}
	unread, err := g.Store.UnreadNotices(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	g.cab.hub.signal(u.ID)
	writeJSON(w, 200, map[string]any{"unread": unread})
}

const (
	// streamLife — сколько живёт одно соединение с панелью. Оно короче срока
	// токена доступа: панель переподключается уже с новым токеном.
	streamLife = 8 * time.Minute
	// streamPoll — как часто счётчик сверяется с хранилищем: так уведомление
	// доходит и тогда, когда сигнал от другого экземпляра потерялся.
	streamPoll = 15 * time.Second
)

// noticeStream держит соединение с открытой панелью (SSE) и присылает число
// непрочитанных уведомлений при каждом его изменении.
func (g *Gateway) noticeStream(w http.ResponseWriter, r *http.Request) {
	u := actor(r)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)

	ch, cancel := g.cab.hub.subscribe(u.ID)
	defer cancel()
	last := -1
	send := func() bool {
		ctx, done := context.WithTimeout(r.Context(), 3*time.Second)
		defer done()
		n, err := g.Store.UnreadNotices(ctx, u.ID)
		if err != nil {
			// Хранилище недоступно: соединение живёт, счётчик придёт позже.
			_, werr := fmt.Fprint(w, ": ожидание\n\n")
			rc.Flush()
			return werr == nil
		}
		if n == last {
			_, werr := fmt.Fprint(w, ": ping\n\n")
			rc.Flush()
			return werr == nil
		}
		last = n
		b, _ := json.Marshal(map[string]int{"unread": n})
		_, werr := fmt.Fprintf(w, "event: unread\ndata: %s\n\n", b)
		rc.Flush()
		return werr == nil
	}
	if !send() {
		return
	}
	poll := time.NewTicker(streamPoll)
	defer poll.Stop()
	end := time.NewTimer(streamLife)
	defer end.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-end.C:
			return
		case <-ch:
			last = -1 // новое уведомление: панель обновит список, даже если счётчик тот же
		case <-poll.C:
			if g.draining.Load() {
				return
			}
		}
		if !send() {
			return
		}
	}
}

// ownerCache помнит, какому сотруднику принадлежит ключ.
type ownerCache struct {
	mu   sync.Mutex
	byID map[string]string
	at   time.Time
}

const ownerTTL = 30 * time.Second

func (c *ownerCache) forget() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

// owner возвращает учётную запись владельца ключа или пустую строку.
func (g *Gateway) owner(keyID string) string {
	c := &g.cab.owners
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) > ownerTTL {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		keys, err := g.Store.OwnedKeys(ctx)
		if err == nil {
			c.byID = make(map[string]string, len(keys))
			for _, k := range keys {
				c.byID[k.ID] = k.UserID
			}
		}
		// При сбое остаётся прежний перечень; следующая попытка — через ownerTTL.
		c.at = time.Now()
	}
	return c.byID[keyID]
}

// noticeRequest сообщает сотруднику, что его запрос отклонён. Не чаще
// одного уведомления на ключ в час: поток отказов не засыпает панель.
func (g *Gateway) noticeRequest(r store.Request) {
	blocked := r.Decision == "block" || r.Error == "response_blocked" || r.Error == "budget_exceeded"
	if !blocked || r.KeyID == "" {
		return
	}
	hour := r.Time.UTC().Format("2006010215")
	mark := r.KeyID + ":" + r.Error + ":" + hour
	if _, seen := g.cab.blockNote.LoadOrStore(mark, true); seen {
		return
	}
	go func() {
		userID := g.owner(r.KeyID)
		if userID == "" {
			return
		}
		title, body := "Запрос отклонён политикой безопасности", "Ключ «"+r.KeyName+"»: в запросе найдены данные, которые запрещено передавать моделям."
		switch r.Error {
		case "response_blocked":
			title, body = "Ответ модели остановлен", "Ключ «"+r.KeyName+"»: проверка ответа нашла в нём запрещённые данные."
		case "budget_exceeded":
			title, body = "Запрос отклонён: бюджет исчерпан", "Ключ «"+r.KeyName+"»: внешние модели недоступны до нового периода, локальные работают."
		}
		g.notify(context.Background(), userID, "block", title, body+" Подробности — в разделе «Мои запросы».", "/cabinet/requests?decision=block", "block:"+mark)
	}()
}

// CabinetJobs выполняет фоновую работу кабинета, пока не отменён ctx:
// закрывает просроченные заявки, предупреждает об истечении ключей и о
// расходе бюджета, принимает сигналы об уведомлениях от других экземпляров.
func (g *Gateway) CabinetJobs(ctx context.Context, every time.Duration) {
	if g.Bus != nil {
		go g.Bus.Subscribe(ctx, noticeChannel, g.cab.hub.signal)
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		g.cabinetTick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// keyWarnDays — за сколько дней до истечения ключа сотрудник получает уведомление.
const keyWarnDays = 3

// cabinetTick — один проход фоновой работы. Несколько экземпляров могут
// выполнять его одновременно: повторные уведомления отсекает признак dedupe.
func (g *Gateway) cabinetTick(ctx context.Context, now time.Time) {
	g.expireClaims(ctx, now)

	users, err := g.Store.ListUsers(ctx)
	if err != nil {
		g.Log.Warn("фоновая работа кабинета: пользователи не прочитаны", "err", err)
		return
	}
	byID, byLogin := map[string]store.User{}, map[string]store.User{}
	for _, u := range users {
		byID[u.ID] = u
		if u.Role == store.RoleDeveloper {
			byLogin[u.Login] = u
		}
	}
	keys, err := g.Store.OwnedKeys(ctx)
	if err != nil {
		g.Log.Warn("фоновая работа кабинета: ключи не прочитаны", "err", err)
		return
	}
	keyUser := map[string]store.OwnedKey{}
	for _, k := range keys {
		keyUser[k.ID] = k
		if !k.Active(now) {
			continue
		}
		u, ok := byID[k.UserID]
		if !ok || u.Disabled || u.Role != store.RoleDeveloper {
			// Отключённый сотрудник не должен сохранять доступ к моделям.
			g.revokeUserKeys(ctx, k.UserID)
			continue
		}
		if k.ExpiresAt != nil && k.ExpiresAt.Sub(now) < keyWarnDays*24*time.Hour {
			g.notify(ctx, k.UserID, "key", "Ключ скоро истечёт",
				fmt.Sprintf("Ключ «%s» действует до %s. Перевыпустить его нельзя будет после истечения — подайте заявку на новый заранее.", k.Name, k.ExpiresAt.Format("02.01.2006 15:04")),
				"/cabinet/keys", "key-expiry:"+k.ID)
		}
	}

	budgets, err := g.Store.ListBudgets(ctx)
	if err != nil {
		g.Log.Warn("фоновая работа кабинета: бюджеты не прочитаны", "err", err)
		return
	}
	for _, b := range budgets {
		var userID, title string
		switch b.Scope {
		case store.ScopeOwner:
			if u, ok := byLogin[b.Subject]; ok {
				userID, title = u.ID, "Личный бюджет"
			}
		case store.ScopeKey:
			if k, ok := keyUser[b.Subject]; ok {
				userID, title = k.UserID, "Бюджет ключа «"+k.Name+"»"
			}
		}
		if userID == "" || b.Limit <= 0 {
			continue
		}
		start := b.PeriodStart(now)
		spent, err := g.Store.Spend(ctx, b.Scope, b.Subject, start)
		if err != nil {
			g.Log.Warn("фоновая работа кабинета: расход не посчитан", "err", err)
			continue
		}
		period := b.ID + ":" + strconv.FormatInt(start.Unix(), 10)
		switch pct := spent / b.Limit * 100; {
		case pct >= 100:
			g.notify(ctx, userID, "budget", title+" исчерпан",
				fmt.Sprintf("Израсходовано %.2f ₽ из %.2f ₽. Внешние модели недоступны до нового периода, локальные работают.", spent, b.Limit),
				"/cabinet", "budget-100:"+period)
		case pct >= 80:
			g.notify(ctx, userID, "budget", title+": израсходовано 80 %",
				fmt.Sprintf("Израсходовано %.2f ₽ из %.2f ₽. Если бюджета не хватит, подайте заявку на повышение.", spent, b.Limit),
				"/cabinet/claims", "budget-80:"+period)
		}
	}
}
