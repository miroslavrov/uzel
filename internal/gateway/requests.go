package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Заявки сотрудников: новый ключ, доступ к модели, повышение предела
// запросов или бюджета. Одобряет руководитель команды сотрудника или
// администратор; одобренное изменение применяется сразу.

const (
	// claimTTL — срок, за который заявку нужно рассмотреть.
	claimTTL = 14 * 24 * time.Hour
	// claimMaxPending — сколько заявок сотрудника могут ждать решения одновременно.
	claimMaxPending = 10
)

// claimSummary описывает заявку одной строкой, для уведомлений.
func claimSummary(c store.Claim) string {
	switch c.Kind {
	case store.ClaimKey:
		return fmt.Sprintf("новый ключ «%s»", c.Params.Name)
	case store.ClaimModel:
		return "доступ к модели " + c.Params.Model
	case store.ClaimRPM:
		return fmt.Sprintf("предел %d запросов в минуту", c.Params.RPM)
	case store.ClaimBudget:
		return fmt.Sprintf("бюджет %.0f ₽ в месяц", c.Params.Limit)
	}
	return c.Kind
}

// claimVisible сообщает, вправе ли пользователь видеть заявку: автор — свою,
// руководитель — заявки своей команды, администратор — все.
func claimVisible(u store.User, c store.Claim) bool {
	switch u.Role {
	case store.RoleAdmin:
		return true
	case store.RoleLead:
		return u.Team != "" && c.Team == u.Team
	}
	return c.UserID == u.ID
}

// claimDecider сообщает, вправе ли пользователь решать по заявке.
func claimDecider(u store.User, c store.Claim) bool {
	return u.Role == store.RoleAdmin || (u.Role == store.RoleLead && u.Team != "" && c.Team == u.Team)
}

func (g *Gateway) claimStep(ctx context.Context, c store.Claim, actor, action, comment string) {
	err := g.Store.AddClaimStep(ctx, store.ClaimStep{ID: store.NewID(), ClaimID: c.ID, Time: time.Now(), Actor: actor, Action: action, Comment: comment})
	if err != nil {
		g.Log.Error("шаг заявки не записан", "err", err, "claim", c.ID)
	}
}

// ownerBudget возвращает личный месячный бюджет сотрудника, если он задан.
func (g *Gateway) ownerBudget(ctx context.Context, login string) (*store.Budget, error) {
	list, err := g.Store.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		if b.Scope == store.ScopeOwner && b.Subject == login && b.Period == "month" {
			return &b, nil
		}
	}
	return nil, nil
}

func (g *Gateway) claimCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind   string            `json:"kind"`
		Params store.ClaimParams `json:"params"`
		Reason string            `json:"reason"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u, ctx := actor(r), r.Context()
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 10 || n > 1000 {
		writeError(w, 400, "invalid_request", "обоснование: от 10 до 1000 знаков")
		return
	}
	p, err := g.Store.Profile(ctx, u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	bad := func(msg string) { writeError(w, 400, "invalid_request", msg) }
	model := func(id string) bool {
		m, ok := g.Models.Get(id)
		return ok && !m.Disabled
	}
	var params store.ClaimParams
	switch in.Kind {
	case store.ClaimKey:
		name := strings.TrimSpace(in.Params.Name)
		if name == "" || len([]rune(name)) > 64 {
			bad("название ключа: от 1 до 64 знаков")
			return
		}
		if len(in.Params.Models) == 0 || len(in.Params.Models) > 50 {
			bad("выберите модели для ключа")
			return
		}
		for _, id := range in.Params.Models {
			if !model(id) {
				bad("модель " + id + " не подключена")
				return
			}
		}
		if in.Params.RPM < 0 || in.Params.RPM > 100000 || in.Params.Days < 0 || in.Params.Days > 365 {
			bad("предел запросов — от 0 до 100000, срок действия — от 0 до 365 дней")
			return
		}
		params = store.ClaimParams{Name: name, Models: in.Params.Models, RPM: in.Params.RPM, Days: in.Params.Days}
	case store.ClaimModel:
		if !model(in.Params.Model) {
			bad("модель не подключена")
			return
		}
		if contains(p.Models, in.Params.Model) {
			bad("эта модель вам уже разрешена")
			return
		}
		params = store.ClaimParams{Model: in.Params.Model}
	case store.ClaimRPM:
		if p.MaxRPM == 0 {
			bad("предел запросов для вас не ограничен")
			return
		}
		if in.Params.RPM <= p.MaxRPM || in.Params.RPM > 100000 {
			bad(fmt.Sprintf("новый предел должен быть больше нынешнего (%d) и не больше 100000", p.MaxRPM))
			return
		}
		params = store.ClaimParams{RPM: in.Params.RPM}
	case store.ClaimBudget:
		cur, err := g.ownerBudget(ctx, u.Login)
		if err != nil {
			g.storageError(w, err)
			return
		}
		if in.Params.Limit <= 0 || in.Params.Limit > 1e9 || (cur != nil && in.Params.Limit <= cur.Limit) {
			bad("новый бюджет должен быть больше нынешнего")
			return
		}
		params = store.ClaimParams{Limit: in.Params.Limit}
	default:
		bad("вид заявки: key, model, rpm или budget")
		return
	}
	pending, err := g.Store.ListClaims(ctx, store.ClaimFilter{UserID: u.ID, Status: store.ClaimPending})
	if err != nil {
		g.storageError(w, err)
		return
	}
	if len(pending) >= claimMaxPending {
		writeError(w, 409, "conflict", fmt.Sprintf("решения ждут уже %d заявок: дождитесь ответа или отзовите лишние", len(pending)))
		return
	}
	now := time.Now()
	c := store.Claim{
		ID: store.NewID(), UserID: u.ID, Login: u.Login, Team: u.Team, Kind: in.Kind, Params: params, Reason: reason,
		Status: store.ClaimPending, CreatedAt: now, ExpiresAt: now.Add(claimTTL),
	}
	if err := g.Store.CreateClaim(ctx, c); err != nil {
		g.storageError(w, err)
		return
	}
	g.claimStep(ctx, c, u.Login, "created", "")
	g.notifyDeciders(ctx, c)
	writeJSON(w, 201, map[string]any{"claim": c})
}

// notifyDeciders сообщает о новой заявке тем, кто вправе её решить.
func (g *Gateway) notifyDeciders(ctx context.Context, c store.Claim) {
	users, err := g.Store.ListUsers(ctx)
	if err != nil {
		g.Log.Warn("уведомление о заявке не отправлено", "err", err)
		return
	}
	for _, u := range users {
		if !u.Disabled && claimDecider(u, c) {
			g.notify(ctx, u.ID, "claim", "Новая заявка от "+c.Login, "Заявка: "+claimSummary(c)+".", "/claims", "")
		}
	}
}

func (g *Gateway) claimMine(w http.ResponseWriter, r *http.Request) {
	list, err := g.Store.ListClaims(r.Context(), store.ClaimFilter{UserID: actor(r).ID})
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"claims": list})
}

// claimQueue — заявки для рассмотрения: руководителю — только своей команды.
func (g *Gateway) claimQueue(w http.ResponseWriter, r *http.Request) {
	f := store.ClaimFilter{Status: r.URL.Query().Get("status"), Team: teamOf(actor(r))}
	list, err := g.Store.ListClaims(r.Context(), f)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"claims": list})
}

// claimFor читает заявку из адреса. Заявка, которую пользователю видеть не
// положено, отвечает так же, как несуществующая.
func (g *Gateway) claimFor(w http.ResponseWriter, r *http.Request, allowed func(store.User, store.Claim) bool) (store.Claim, bool) {
	c, err := g.Store.ClaimByID(r.Context(), r.PathValue("id"))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return c, false
	}
	if err != nil || !allowed(actor(r), c) {
		notFound(w, "заявка")
		return c, false
	}
	return c, true
}

func (g *Gateway) claimGet(w http.ResponseWriter, r *http.Request) {
	c, ok := g.claimFor(w, r, claimVisible)
	if !ok {
		return
	}
	steps, err := g.Store.ClaimSteps(r.Context(), c.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"claim": c, "steps": steps})
}

func (g *Gateway) claimCancel(w http.ResponseWriter, r *http.Request) {
	c, ok := g.claimFor(w, r, func(u store.User, c store.Claim) bool { return c.UserID == u.ID })
	if !ok {
		return
	}
	now := time.Now()
	c.Status, c.DecidedBy, c.DecidedAt = store.ClaimCancelled, actor(r).Login, &now
	if err := g.Store.DecideClaim(r.Context(), c); err != nil {
		g.claimConflict(w, err)
		return
	}
	g.claimStep(r.Context(), c, actor(r).Login, "cancelled", "")
	writeJSON(w, 200, map[string]any{"claim": c})
}

func (g *Gateway) claimConflict(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrConflict):
		writeError(w, 409, "conflict", "по заявке уже принято решение")
	case errors.Is(err, store.ErrNotFound):
		notFound(w, "заявка")
	default:
		g.storageError(w, err)
	}
}

func (g *Gateway) claimDecide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve *bool  `json:"approve"`
		Comment string `json:"comment"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c, ok := g.claimFor(w, r, claimDecider)
	if !ok {
		return
	}
	ctx, me := r.Context(), actor(r)
	comment := strings.TrimSpace(in.Comment)
	if in.Approve == nil || len([]rune(comment)) > 1000 {
		writeError(w, 400, "invalid_request", "укажите решение (approve) и комментарий не длиннее 1000 знаков")
		return
	}
	if !*in.Approve && comment == "" {
		writeError(w, 400, "invalid_request", "при отклонении нужен комментарий")
		return
	}
	now := time.Now()
	if c.Status == store.ClaimPending && now.After(c.ExpiresAt) {
		g.expireClaims(ctx, now)
		writeError(w, 409, "conflict", "срок рассмотрения заявки истёк")
		return
	}
	c.DecidedBy, c.DecidedAt, c.Comment = me.Login, &now, comment
	if !*in.Approve {
		c.Status = store.ClaimRejected
		if err := g.Store.DecideClaim(ctx, c); err != nil {
			g.claimConflict(w, err)
			return
		}
		g.claimStep(ctx, c, me.Login, "rejected", comment)
		g.notify(ctx, c.UserID, "claim", "Заявка отклонена", "Заявка: "+claimSummary(c)+". Комментарий: "+comment, "/cabinet/claims", "")
		writeJSON(w, 200, map[string]any{"claim": c})
		return
	}
	// Перед одобрением проверяется, что изменение ещё можно применить.
	u, err := g.Store.UserByID(ctx, c.UserID)
	if err != nil || u.Disabled || u.Role != store.RoleDeveloper {
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			g.storageError(w, err)
			return
		}
		writeError(w, 409, "conflict", "учётная запись сотрудника отключена или удалена")
		return
	}
	for _, id := range append(append([]string{}, c.Params.Models...), c.Params.Model) {
		if m, ok := g.Models.Get(id); id != "" && (!ok || m.Disabled) {
			writeError(w, 409, "conflict", "модель "+id+" больше не подключена")
			return
		}
	}
	// Состояние меняется первым: два одновременных одобрения не применят изменение дважды.
	c.Status = store.ClaimApproved
	if err := g.Store.DecideClaim(ctx, c); err != nil {
		g.claimConflict(w, err)
		return
	}
	g.claimStep(ctx, c, me.Login, "approved", comment)
	result, err := g.applyClaim(ctx, u, c)
	if err != nil {
		g.Log.Error("одобренная заявка не применена", "err", err, "claim", c.ID)
		g.claimStep(ctx, c, "шлюз", "failed", "изменение не применено: сбой хранилища")
		writeError(w, 503, "storage_unavailable", "заявка одобрена, но изменение применить не удалось: повторите его вручную")
		return
	}
	c.Result = result
	g.claimStep(ctx, c, "шлюз", "applied", result)
	g.notify(ctx, c.UserID, "claim", "Заявка одобрена", result, "/cabinet/claims", "")
	writeJSON(w, 200, map[string]any{"claim": c})
}

// applyClaim применяет одобренную заявку и возвращает описание изменения.
func (g *Gateway) applyClaim(ctx context.Context, u store.User, c store.Claim) (string, error) {
	p, err := g.Store.Profile(ctx, u.ID)
	if err != nil {
		return "", err
	}
	switch c.Kind {
	case store.ClaimModel:
		if !contains(p.Models, c.Params.Model) {
			p.Models = append(p.Models, c.Params.Model)
		}
		return "Открыт доступ к модели " + c.Params.Model + ". Выпустите или перевыпустите ключ, чтобы ею пользоваться.", g.Store.SaveProfile(ctx, p)
	case store.ClaimRPM:
		if p.MaxRPM != 0 && c.Params.RPM > p.MaxRPM {
			p.MaxRPM = c.Params.RPM
		}
		return fmt.Sprintf("Предел повышен до %d запросов в минуту. Он действует для новых и перевыпущенных ключей.", c.Params.RPM), g.Store.SaveProfile(ctx, p)
	case store.ClaimBudget:
		cur, err := g.ownerBudget(ctx, u.Login)
		if err != nil {
			return "", err
		}
		b := store.Budget{ID: store.NewID(), Scope: store.ScopeOwner, Subject: u.Login, Period: "month", Limit: c.Params.Limit, CreatedAt: time.Now()}
		if err := g.Store.CreateBudget(ctx, b); err != nil {
			return "", err
		}
		if cur != nil {
			if err := g.Store.DeleteBudget(ctx, cur.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return "", err
			}
		}
		g.resetBudgets(ctx)
		return fmt.Sprintf("Личный бюджет: %.0f ₽ в месяц.", c.Params.Limit), nil
	case store.ClaimKey:
		// Одобренные модели и предел становятся разрешёнными сотруднику.
		for _, id := range c.Params.Models {
			if !contains(p.Models, id) {
				p.Models = append(p.Models, id)
			}
		}
		if p.MaxRPM != 0 && c.Params.RPM > p.MaxRPM {
			p.MaxRPM = c.Params.RPM
		}
		// Одобренный ключ выпускается и сверх прежнего предела числа ключей:
		// предел поднимается, чтобы кабинет не показывал превышение.
		keys, err := g.ownKeys(ctx, u)
		if err != nil {
			return "", err
		}
		if n := activeCount(keys, time.Now()) + 1; n > p.MaxKeys {
			p.MaxKeys = n
		}
		if err := g.Store.SaveProfile(ctx, p); err != nil {
			return "", err
		}
		rpm := c.Params.RPM
		if p.MaxRPM > 0 && rpm == 0 {
			rpm = p.MaxRPM
		}
		var exp *time.Time
		if c.Params.Days > 0 {
			t := time.Now().AddDate(0, 0, c.Params.Days)
			exp = &t
		}
		// Секрет этого ключа никому не показывается: одобряющий не должен его
		// знать. Сотрудник получает свой секрет перевыпуском.
		k, _, err := g.issueKey(ctx, u, c.Params.Name, c.Params.Models, rpm, exp)
		if err != nil {
			return "", err
		}
		return "Ключ «" + k.Name + "» создан. Чтобы получить секрет, нажмите «Перевыпустить» в разделе «Мои ключи».", nil
	}
	return "", fmt.Errorf("неизвестный вид заявки %q", c.Kind)
}

// expireClaims закрывает заявки, которые не рассмотрели в срок.
func (g *Gateway) expireClaims(ctx context.Context, now time.Time) {
	list, err := g.Store.ExpireClaims(ctx, now)
	if err != nil {
		g.Log.Warn("просроченные заявки не закрыты", "err", err)
		return
	}
	for _, c := range list {
		g.claimStep(ctx, c, "шлюз", "expired", "")
		g.notify(ctx, c.UserID, "claim", "Заявка не рассмотрена в срок", "Заявка: "+claimSummary(c)+". Её можно подать заново.", "/cabinet/claims", "claim-expired:"+c.ID)
	}
}
