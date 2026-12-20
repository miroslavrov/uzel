package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

func (g *Gateway) adminListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := g.Store.ListKeys(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"keys": keys})
}

func (g *Gateway) adminCreateKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string     `json:"name"`
		Owner     string     `json:"owner"`
		Models    []string   `json:"models"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		writeError(w, 400, "invalid_request", "укажите название ключа")
		return
	}
	for _, id := range in.Models {
		if _, ok := g.Models.Get(id); !ok {
			writeError(w, 400, "invalid_request", "модель "+id+" не подключена")
			return
		}
	}
	secret, prefix := store.NewSecret()
	k := store.Key{
		ID: store.NewID(), Name: in.Name, Owner: strings.TrimSpace(in.Owner), Prefix: prefix,
		Hash: store.HashSecret(secret), Models: append([]string{}, in.Models...),
		CreatedAt: time.Now(), ExpiresAt: in.ExpiresAt,
	}
	if err := g.Store.CreateKey(r.Context(), k); err != nil {
		g.storageError(w, err)
		return
	}
	// Ключ показывается один раз: в хранилище остаётся только хеш.
	writeJSON(w, 201, map[string]any{"key": k, "secret": secret})
}

func (g *Gateway) adminRevokeKey(w http.ResponseWriter, r *http.Request) {
	err := g.Store.RevokeKey(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "not_found", "ключ не найден")
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (g *Gateway) adminListRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.RequestFilter{KeyID: q.Get("key_id"), Decision: q.Get("decision")}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, 400, "invalid_request", "before: нужен момент времени в формате RFC 3339")
			return
		}
		f.Before = t
	}
	list, err := g.Store.ListRequests(r.Context(), f)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"requests": list})
}

func (g *Gateway) adminGetPolicy(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, g.Checker.Policy())
}

func (g *Gateway) adminPutPolicy(w http.ResponseWriter, r *http.Request) {
	var p policy.Policy
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса: "+err.Error())
		return
	}
	// Сначала проверка на копии, затем сохранение, затем применение:
	// некорректная политика не попадает ни в базу, ни в работу.
	probe := p
	if err := probe.Normalize(); err != nil {
		writeError(w, 400, "invalid_policy", err.Error())
		return
	}
	prev := g.Checker.Policy()
	if err := g.ApplyPolicy(probe); err != nil {
		writeError(w, 400, "invalid_policy", err.Error())
		return
	}
	version, err := g.Store.SavePolicy(r.Context(), probe, "admin")
	if err != nil {
		g.ApplyPolicy(prev)
		g.storageError(w, err)
		return
	}
	probe.Version = version
	g.ApplyPolicy(probe)
	writeJSON(w, 200, probe)
}

func (g *Gateway) adminPolicyHistory(w http.ResponseWriter, r *http.Request) {
	list, err := g.Store.ListPolicies(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"versions": list})
}

func (g *Gateway) adminListModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]any{"models": g.Models.List(), "mode": g.Mode})
}

func (g *Gateway) storageError(w http.ResponseWriter, err error) {
	g.Log.Error("хранилище", "err", err)
	writeError(w, 503, "storage_unavailable", "хранилище недоступно")
}
