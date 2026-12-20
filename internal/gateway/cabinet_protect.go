package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

const docProtection = "protection"

// Действия при находке в ответе модели.
const (
	ReplyPass   = "pass"   // пропустить, отметив в журнале
	ReplyRedact = "redact" // заменить найденное меткой
	ReplyCut    = "cut"    // оборвать ответ
)

// Действия при признаках внедрения инструкций в результате инструмента.
const (
	InjectMark  = "mark"  // только отметка в журнале
	InjectLocal = "local" // запрос остаётся в локальной зоне
	InjectBlock = "block" // запрос отклоняется
)

// Protection — дополнительные правила политики: кэш ответов, проверка
// ответов модели, защита от внедрения инструкций и обязательность второго
// фактора. Хранится отдельным документом настроек с номером версии. По
// умолчанию всё выключено.
type Protection struct {
	Cache     CacheRules     `json:"cache"`
	Reply     ReplyRules     `json:"reply"`
	Injection InjectionRules `json:"injection"`
	Auth      AuthRules      `json:"auth"`
}

// CacheRules — кэш точных совпадений ответов внешних моделей.
type CacheRules struct {
	Enabled bool `json:"enabled"`
	// TTLSeconds — срок хранения ответа.
	TTLSeconds int `json:"ttl_seconds"`
	// Models и Keys — для каких моделей и ключей кэш включён.
	Models []string `json:"models"`
	Keys   []string `json:"keys"`
	// Shared: ответ, запомненный для одного ключа, отдаётся и другим ключам.
	// По умолчанию у каждого ключа своя память.
	Shared bool `json:"shared"`
}

// ReplyRules — проверка ответа внешней модели жёсткими правилами.
type ReplyRules struct {
	Enabled  bool   `json:"enabled"`
	Secret   string `json:"secret"`
	Personal string `json:"personal"`
}

// InjectionRules — защита от внедрения инструкций в результатах инструментов.
type InjectionRules struct {
	Enabled bool   `json:"enabled"`
	Action  string `json:"action"`
}

// AuthRules — требования к входу в панель.
type AuthRules struct {
	// TOTPRoles — роли, которым второй фактор обязателен.
	TOTPRoles []string `json:"totp_roles"`
}

func defaultProtection() Protection {
	return Protection{
		Cache:     CacheRules{TTLSeconds: 600, Models: []string{}, Keys: []string{}},
		Reply:     ReplyRules{Secret: ReplyRedact, Personal: ReplyRedact},
		Injection: InjectionRules{Action: InjectMark},
		Auth:      AuthRules{TOTPRoles: []string{}},
	}
}

func (p *Protection) normalize() error {
	if p.Cache.TTLSeconds < 10 || p.Cache.TTLSeconds > 86400 {
		return errors.New("срок хранения в кэше: от 10 секунд до 24 часов")
	}
	if len(p.Cache.Models) > 200 || len(p.Cache.Keys) > 1000 {
		return errors.New("слишком длинный перечень моделей или ключей кэша")
	}
	for name, a := range map[string]string{"секрет": p.Reply.Secret, "персональные данные": p.Reply.Personal} {
		if a != ReplyPass && a != ReplyRedact && a != ReplyCut {
			return fmt.Errorf("проверка ответа, %s: действие pass, redact или cut", name)
		}
	}
	if a := p.Injection.Action; a != InjectMark && a != InjectLocal && a != InjectBlock {
		return errors.New("внедрение инструкций: действие mark, local или block")
	}
	for _, r := range p.Auth.TOTPRoles {
		if r != store.RoleAdmin && r != store.RoleSecurity {
			return errors.New("второй фактор делается обязательным только для ролей admin и security")
		}
	}
	if p.Cache.Models == nil {
		p.Cache.Models = []string{}
	}
	if p.Cache.Keys == nil {
		p.Cache.Keys = []string{}
	}
	if p.Auth.TOTPRoles == nil {
		p.Auth.TOTPRoles = []string{}
	}
	return nil
}

type protectionState struct {
	p       Protection
	version int
	at      time.Time
	// broken: документ в хранилище не читается. Тогда действуют самые
	// строгие настройки проверки, а кэш выключен.
	broken bool
}

// protectionTTL — как долго экземпляр пользуется прочитанными настройками.
const protectionTTL = 2 * time.Second

// strictProtection — настройки на случай сбоя: проверка включена с самыми
// строгими действиями, кэш выключен.
func strictProtection() Protection {
	p := defaultProtection()
	p.Reply = ReplyRules{Enabled: true, Secret: ReplyCut, Personal: ReplyCut}
	p.Injection = InjectionRules{Enabled: true, Action: InjectBlock}
	return p
}

// protection возвращает действующие настройки. Они перечитываются из
// хранилища не чаще раза в protectionTTL; если хранилище недоступно,
// действуют последние прочитанные.
func (g *Gateway) protection() Protection {
	return g.protectionState(context.Background()).p
}

func (g *Gateway) protectionState(ctx context.Context) *protectionState {
	st := g.cab.protection.Load()
	if st != nil && time.Since(st.at) < protectionTTL {
		return st
	}
	g.cab.protMu.Lock()
	defer g.cab.protMu.Unlock()
	if st = g.cab.protection.Load(); st != nil && time.Since(st.at) < protectionTTL {
		return st
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	next := &protectionState{p: defaultProtection(), at: time.Now()}
	doc, err := g.Store.GetDoc(ctx, docProtection)
	switch {
	case errors.Is(err, store.ErrNotFound):
		// Настроек ещё нет: всё выключено.
	case err != nil:
		if st != nil {
			// Хранилище недоступно: остаются последние известные настройки.
			next = &protectionState{p: st.p, version: st.version, broken: st.broken, at: time.Now()}
		} else {
			next.p, next.broken = strictProtection(), true
		}
		g.Log.Warn("настройки защиты ответов не прочитаны", "err", err)
	default:
		p := defaultProtection()
		if json.Unmarshal(doc.Value, &p) != nil || p.normalize() != nil {
			g.Log.Error("настройки защиты ответов повреждены: действуют самые строгие")
			next.p, next.broken = strictProtection(), true
		} else {
			next.p = p
		}
		next.version = doc.Version
	}
	g.cab.protection.Store(next)
	return next
}

func (g *Gateway) protectionView(ctx context.Context) map[string]any {
	st := g.protectionState(ctx)
	stats, err := g.Store.CacheStats(ctx, time.Now().AddDate(0, 0, -29))
	if err != nil {
		stats = []store.CacheDay{}
	}
	return map[string]any{
		"protection": st.p, "version": st.version, "broken": st.broken,
		"cache_available": g.Cache != nil, "cache_stats": stats,
		"injection_rules": injectionRuleNames(),
	}
}

func (g *Gateway) protectionGet(w http.ResponseWriter, r *http.Request) {
	// Страница настроек читает хранилище напрямую: изменения, сохранённые
	// через другой экземпляр шлюза, видны сразу.
	g.cab.protection.Store(nil)
	writeJSON(w, 200, g.protectionView(r.Context()))
}

func (g *Gateway) protectionPut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Protection Protection `json:"protection"`
		Version    int        `json:"version"`
	}
	in.Protection = defaultProtection()
	if !readJSON(w, r, &in) {
		return
	}
	p := in.Protection
	if err := p.normalize(); err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	for _, id := range p.Cache.Models {
		if _, ok := g.Models.Get(id); !ok {
			writeError(w, 400, "invalid_request", "модель "+id+" не подключена")
			return
		}
	}
	// Требования к входу меняет только администратор.
	if cur := g.protectionState(r.Context()).p; actor(r).Role != store.RoleAdmin && fmt.Sprint(cur.Auth.TOTPRoles) != fmt.Sprint(p.Auth.TOTPRoles) {
		forbidden(w)
		return
	}
	raw, _ := json.Marshal(p)
	if _, err := g.Store.PutDoc(r.Context(), docProtection, raw, in.Version); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, 409, "conflict", "настройки уже изменил кто-то другой: обновите страницу")
			return
		}
		g.storageError(w, err)
		return
	}
	g.cab.protection.Store(nil)
	writeJSON(w, 200, g.protectionView(r.Context()))
}
