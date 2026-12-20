package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
)

// Один набор проверок для обеих реализаций. PostgreSQL проверяется,
// если задана переменная UZEL_TEST_DATABASE_URL.
func TestMemory(t *testing.T) {
	s := NewMemory()
	suite(t, s)
	batch(t, s)
	accounts(t, s)
}

func TestPostgres(t *testing.T) {
	url := os.Getenv("UZEL_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("UZEL_TEST_DATABASE_URL не задана")
	}
	ctx := context.Background()
	pg, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if _, err := pg.db.Exec(ctx, `truncate keys, requests, policies, budgets, users, sessions, settings, events cascade`); err != nil {
		t.Fatal(err)
	}
	suite(t, pg)
	batch(t, pg)
	accounts(t, pg)
}

// Пачка записей журнала вставляется целиком, а повторная вставка той же
// пачки (после сбоя, когда неизвестно, дошла ли первая) не создаёт дубликатов.
func batch(t *testing.T, s Store) {
	ctx := context.Background()
	if err := s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := s.ListRequests(ctx, RequestFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	var list []Request
	for i := 0; i < 50; i++ {
		list = append(list, Request{ID: NewID(), Time: time.Now().UTC(), KeyID: "k", API: "openai", Decision: "external", Status: 200, Cost: 1})
	}
	for _, part := range [][]Request{list[:30], list[:30], list[20:], nil} {
		if err := s.InsertRequests(ctx, part); err != nil {
			t.Fatal(err)
		}
	}
	after, err := s.ListRequests(ctx, RequestFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if len(after)-len(before) != 50 {
		t.Fatalf("добавлено записей: %d, ожидалось 50", len(after)-len(before))
	}
}

func suite(t *testing.T, s Store) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	secret, prefix := NewSecret()
	k := Key{ID: NewID(), Name: "ключ", Owner: "ivanov", Team: "платформа", Project: "гранит", RPM: 30,
		Prefix: prefix, Hash: HashSecret(secret), Models: []string{"m1"}, CreatedAt: now}
	if err := s.CreateKey(ctx, k); err != nil {
		t.Fatal(err)
	}
	got, err := s.KeyByHash(ctx, k.Hash)
	if err != nil || got.Team != "платформа" || got.RPM != 30 || len(got.Models) != 1 || !got.Active(now) {
		t.Fatalf("ключ: %+v %v", got, err)
	}
	if _, err := s.KeyByHash(ctx, "нет"); err != ErrNotFound {
		t.Fatalf("ожидалась ErrNotFound, получено %v", err)
	}
	if err := s.RevokeKey(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.KeyByHash(ctx, k.Hash); got.Active(time.Now()) {
		t.Fatal("отозванный ключ действует")
	}
	if err := s.RevokeKey(ctx, "нет"); err != ErrNotFound {
		t.Fatalf("отзыв несуществующего ключа: %v", err)
	}

	p := policy.Default()
	v1, err := s.SavePolicy(ctx, p, "a")
	if err != nil || v1 != 1 {
		t.Fatalf("версия %d %v", v1, err)
	}
	p.Dictionary.Codenames = []string{"Гранит"}
	if v2, _ := s.SavePolicy(ctx, p, "b"); v2 != 2 {
		t.Fatalf("версия %d", v2)
	}
	latest, err := s.LatestPolicy(ctx)
	if err != nil || latest.Policy.Version != 2 || latest.Author != "b" || len(latest.Policy.Dictionary.Codenames) != 1 {
		t.Fatalf("политика: %+v %v", latest, err)
	}

	mk := func(age time.Duration, decision, model, team string, cost float64, findings ...policy.Finding) {
		r := Request{ID: NewID(), Time: now.Add(-age), KeyID: k.ID, KeyName: k.Name, Owner: k.Owner, Team: team, Project: k.Project,
			API: "openai", ModelRequested: model, ModelUsed: model, Zone: "external", Decision: decision, Reason: "r",
			Findings: findings, PolicyVersion: 2, Status: 200, TokensIn: 10, TokensOut: 5, Cost: cost}
		if err := s.InsertRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	f := policy.Finding{Finding: rules.Finding{Class: rules.ClassPersonal, Rule: "inn", Start: 1, End: 5}, Message: 2}
	mk(0, "external", "m1", "платформа", 1.5)
	mk(time.Minute, "local", "m2", "платформа", 0, f, f)
	mk(2*time.Minute, "block", "m1", "другая", 0.5)
	mk(72*time.Hour, "external", "m1", "платформа", 100)

	list, err := s.ListRequests(ctx, RequestFilter{Decision: "local"})
	if err != nil || len(list) != 1 || len(list[0].Findings) != 2 || list[0].Findings[0].Message != 2 || list[0].Team != "платформа" {
		t.Fatalf("журнал: %+v %v", list, err)
	}
	if list, _ = s.ListRequests(ctx, RequestFilter{Limit: 2}); len(list) != 2 || list[0].Decision != "external" {
		t.Fatalf("порядок журнала: %+v", list)
	}
	if list, _ = s.ListRequests(ctx, RequestFilter{Before: now.Add(-time.Hour)}); len(list) != 1 {
		t.Fatalf("отбор по времени: %d", len(list))
	}

	from := now.Add(-time.Hour)
	if v, _ := s.Spend(ctx, ScopeTeam, "платформа", from); v != 1.5 {
		t.Fatalf("расход команды: %v", v)
	}
	if v, _ := s.Spend(ctx, ScopeGlobal, "", from); v != 2 {
		t.Fatalf("общий расход: %v", v)
	}
	if v, _ := s.Spend(ctx, ScopeKey, k.ID, now.Add(-100*time.Hour)); v != 102 {
		t.Fatalf("расход ключа: %v", v)
	}

	st, err := s.Stats(ctx, from, now.Add(time.Second), "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Total.Requests != 3 || st.Total.Cost != 2 || st.Total.TokensIn != 30 {
		t.Fatalf("итоги: %+v", st.Total)
	}
	if st.Decisions["external"] != 1 || st.Decisions["local"] != 1 || st.Decisions["block"] != 1 || st.Classes["personal"] != 1 {
		t.Fatalf("решения: %+v %+v", st.Decisions, st.Classes)
	}
	if len(st.Models) != 2 || st.Models[0].Name != "m1" || st.Models[0].Cost != 2 || len(st.Teams) != 2 || st.Teams[0].Name != "платформа" {
		t.Fatalf("разрезы: %+v %+v", st.Models, st.Teams)
	}
	days := 0
	for _, d := range st.Days {
		days += d.Requests
		if d.External+d.Local+d.Block+d.Mask != d.Requests {
			t.Fatalf("день: %+v", d)
		}
	}
	if days != 3 {
		t.Fatalf("по дням: %+v", st.Days)
	}

	b := Budget{ID: NewID(), Scope: ScopeTeam, Subject: "платформа", Period: "month", Limit: 500, CreatedAt: now}
	if err := s.CreateBudget(ctx, b); err != nil {
		t.Fatal(err)
	}
	if bs, _ := s.ListBudgets(ctx); len(bs) != 1 || bs[0].Limit != 500 || !bs[0].AppliesTo(k) {
		t.Fatalf("бюджеты: %+v", bs)
	}
	if err := s.DeleteBudget(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBudget(ctx, b.ID); err != ErrNotFound {
		t.Fatalf("повторное удаление: %v", err)
	}
}

func accounts(t *testing.T, s Store) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	u := User{ID: NewID(), Login: "Ivanov", Name: "Иванов", Role: RoleAdmin, PasswordHash: "h", CreatedAt: now}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, User{ID: NewID(), Login: "ivanov", Role: RoleViewer, CreatedAt: now}); !errors.Is(err, ErrConflict) {
		t.Fatalf("повторный логин: %v", err)
	}
	if got, err := s.UserByLogin(ctx, "IVANOV"); err != nil || got.ID != u.ID || got.PasswordHash != "h" {
		t.Fatalf("%+v %v", got, err)
	}
	u.Role, u.Disabled = RoleViewer, true
	if err := s.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if got, err := s.UserByID(ctx, u.ID); err != nil || got.Role != RoleViewer || !got.Disabled {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.UserByID(ctx, "нет"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}

	for _, id := range []string{"s1", "s2", "s3"} {
		if err := s.CreateSession(ctx, Session{ID: id, UserID: u.ID, Hash: "h-" + id, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.SessionByHash(ctx, "h-s2"); err != nil || got.ID != "s2" || got.UserID != u.ID {
		t.Fatalf("%+v %v", got, err)
	}
	s.DeleteSession(ctx, "s1")
	s.DeleteUserSessions(ctx, u.ID, "s2")
	if _, err := s.SessionByHash(ctx, "h-s3"); !errors.Is(err, ErrNotFound) {
		t.Fatal("сеанс не удалён")
	}
	if _, err := s.SessionByHash(ctx, "h-s2"); err != nil {
		t.Fatal("удалён текущий сеанс")
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByHash(ctx, "h-s2"); !errors.Is(err, ErrNotFound) {
		t.Fatal("сеансы удалённого пользователя остались")
	}
	if list, _ := s.ListUsers(ctx); len(list) != 0 {
		t.Fatalf("%+v", list)
	}

	if _, err := s.GetDoc(ctx, "catalog"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if v, err := s.PutDoc(ctx, "catalog", []byte(`{"a":1}`), 0); err != nil || v != 1 {
		t.Fatal(v, err)
	}
	if _, err := s.PutDoc(ctx, "catalog", []byte(`{"a":2}`), 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("повторное создание: %v", err)
	}
	if v, err := s.PutDoc(ctx, "catalog", []byte(`{"a":3}`), 1); err != nil || v != 2 {
		t.Fatal(v, err)
	}
	if _, err := s.PutDoc(ctx, "catalog", []byte(`{"a":4}`), 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("запись с устаревшей версией: %v", err)
	}
	if d, err := s.GetDoc(ctx, "catalog"); err != nil || d.Version != 2 || !strings.Contains(string(d.Value), "3") {
		t.Fatalf("%s %d %v", d.Value, d.Version, err)
	}

	for i := 0; i < 3; i++ {
		s.InsertEvent(ctx, Event{ID: NewID(), Time: now.Add(time.Duration(i) * time.Second), Actor: "ivanov", Action: "POST /x", Status: 200 + i})
	}
	if ev, err := s.ListEvents(ctx, 2); err != nil || len(ev) != 2 || ev[0].Status != 202 {
		t.Fatalf("%+v %v", ev, err)
	}
}
