package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestCabinetMemory(t *testing.T) { cabinetSuite(t, NewMemory()) }

func TestCabinetPostgres(t *testing.T) {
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
	if _, err := pg.db.Exec(ctx, `truncate keys, requests, users, sessions, claims, claim_steps, notices, cache_stats cascade`); err != nil {
		t.Fatal(err)
	}
	cabinetSuite(t, pg)
}

// cabinetSuite проверяет хранилище кабинета одинаково для памяти и PostgreSQL.
func cabinetSuite(t *testing.T, s Store) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []User{
		{ID: "u1", Login: "dev", Role: RoleDeveloper, Team: "core", CreatedAt: now},
		{ID: "u2", Login: "other", Role: RoleDeveloper, Team: "web", CreatedAt: now},
	} {
		check(s.CreateUser(ctx, u))
	}

	// Профиль: у записи без профиля он пустой.
	p, err := s.Profile(ctx, "u1")
	check(err)
	if p.UserID != "u1" || p.MustChange || p.TOTPEnabled || len(p.Models) != 0 {
		t.Fatalf("пустой профиль: %+v", p)
	}
	p = Profile{UserID: "u1", MustChange: true, TOTPSecret: "s", TOTPEnabled: true, TOTPStep: 42, BackupCodes: []string{"a", "b"}, Models: []string{"m1"}, MaxRPM: 60, MaxKeys: 2, PasswordAt: &now}
	check(s.SaveProfile(ctx, p))
	p.MaxKeys = 3
	check(s.SaveProfile(ctx, p))
	got, err := s.Profile(ctx, "u1")
	check(err)
	if !got.MustChange || got.TOTPSecret != "s" || got.TOTPStep != 42 || len(got.BackupCodes) != 2 || got.Models[0] != "m1" || got.MaxKeys != 3 || got.PasswordAt == nil || !got.PasswordAt.Equal(now) {
		t.Fatalf("профиль: %+v", got)
	}

	// Приглашения: поиск по хешу, одноразовость.
	check(s.CreateInvite(ctx, Invite{ID: "i1", UserID: "u1", Hash: "h1", CreatedBy: "admin", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	inv, err := s.InviteByHash(ctx, "h1")
	check(err)
	if inv.UserID != "u1" || inv.UsedAt != nil {
		t.Fatalf("приглашение: %+v", inv)
	}
	if _, err := s.InviteByHash(ctx, "нет"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("неизвестное приглашение: %v", err)
	}
	check(s.UseInvite(ctx, "i1", now))
	if err := s.UseInvite(ctx, "i1", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("повторное использование приглашения: %v", err)
	}
	if inv, _ := s.InviteByHash(ctx, "h1"); inv.UsedAt == nil {
		t.Fatal("приглашение не отмечено использованным")
	}
	check(s.DeleteUserInvites(ctx, "u1"))
	if _, err := s.InviteByHash(ctx, "h1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("приглашение не удалено: %v", err)
	}

	// Сеансы: только свои, без хеша токена.
	check(s.CreateSession(ctx, Session{ID: "s1", UserID: "u1", Hash: "x1", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	check(s.CreateSession(ctx, Session{ID: "s2", UserID: "u2", Hash: "x2", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	check(s.SetSessionMeta(ctx, "s1", "Firefox", "10.0.0.1", now.Add(-time.Hour)))
	sessions, err := s.ListSessions(ctx, "u1")
	check(err)
	if len(sessions) != 1 || sessions[0].ID != "s1" || sessions[0].Agent != "Firefox" || sessions[0].IP != "10.0.0.1" || !sessions[0].StartedAt.Equal(now.Add(-time.Hour)) {
		t.Fatalf("сеансы: %+v", sessions)
	}

	// Владельцы ключей, журнал и сводка по своим ключам.
	for _, k := range []Key{
		{ID: "ck1", Name: "первый", Owner: "dev", Hash: "kh1", Prefix: "p1", CreatedAt: now},
		{ID: "ck2", Name: "второй", Owner: "other", Hash: "kh2", Prefix: "p2", CreatedAt: now},
		{ID: "ck3", Name: "прежний", Hash: "kh3", Prefix: "p3", CreatedAt: now},
	} {
		check(s.CreateKey(ctx, k))
	}
	check(s.SetKeyUser(ctx, "ck1", "u1"))
	check(s.SetKeyUser(ctx, "ck2", "u2"))
	if err := s.SetKeyUser(ctx, "нет", "u1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("владелец неизвестного ключа: %v", err)
	}
	keys, err := s.KeysOfUser(ctx, "u1")
	check(err)
	if len(keys) != 1 || keys[0].ID != "ck1" {
		t.Fatalf("ключи сотрудника: %+v", keys)
	}
	owned, err := s.OwnedKeys(ctx)
	check(err)
	if len(owned) != 2 {
		t.Fatalf("ключи с владельцем: %+v", owned)
	}
	// Ключ без владельца остаётся рабочим.
	if k, err := s.KeyByHash(ctx, "kh3"); err != nil || k.ID != "ck3" {
		t.Fatalf("прежний ключ: %v", err)
	}
	for i, r := range []Request{
		{ID: NewID(), Time: now.Add(-3 * time.Minute), KeyID: "ck1", Decision: "external", Cost: 2, Status: 200},
		{ID: NewID(), Time: now.Add(-2 * time.Minute), KeyID: "ck1", Decision: "block", Status: 403},
		{ID: NewID(), Time: now.Add(-time.Minute), KeyID: "ck2", Decision: "external", Cost: 5, Status: 200},
	} {
		if err := s.InsertRequest(ctx, r); err != nil {
			t.Fatalf("запись %d: %v", i, err)
		}
	}
	reqs, err := s.ListRequestsByKeys(ctx, []string{"ck1"}, RequestFilter{})
	check(err)
	if len(reqs) != 2 || reqs[0].Decision != "block" {
		t.Fatalf("свои запросы: %+v", reqs)
	}
	reqs, err = s.ListRequestsByKeys(ctx, []string{"ck1"}, RequestFilter{Decision: "external", Limit: 10})
	check(err)
	if len(reqs) != 1 || reqs[0].Cost != 2 {
		t.Fatalf("отбор по решению: %+v", reqs)
	}
	reqs, err = s.ListRequestsByKeys(ctx, []string{"ck1"}, RequestFilter{Before: now.Add(-150 * time.Second)})
	check(err)
	if len(reqs) != 1 || reqs[0].Decision != "external" {
		t.Fatalf("догрузка журнала: %+v", reqs)
	}
	// Пустой перечень ключей — пустой ответ, а не весь журнал.
	reqs, err = s.ListRequestsByKeys(ctx, nil, RequestFilter{})
	check(err)
	if len(reqs) != 0 {
		t.Fatalf("запросы без ключей: %d", len(reqs))
	}
	st, err := s.StatsByKeys(ctx, []string{"ck1"}, now.Add(-time.Hour), now.Add(time.Hour))
	check(err)
	if st.Total.Requests != 2 || st.Total.Cost != 2 || st.Decisions["block"] != 1 {
		t.Fatalf("сводка по своим ключам: %+v", st.Total)
	}
	st, err = s.StatsByKeys(ctx, nil, now.Add(-time.Hour), now.Add(time.Hour))
	check(err)
	if st.Total.Requests != 0 {
		t.Fatalf("сводка без ключей: %+v", st.Total)
	}

	// Заявки.
	c1 := Claim{ID: "c1", UserID: "u1", Login: "dev", Team: "core", Kind: ClaimKey, Params: ClaimParams{Name: "ключ", Models: []string{"m1"}, RPM: 10, Days: 5}, Reason: "нужно", Status: ClaimPending, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	c2 := Claim{ID: "c2", UserID: "u2", Login: "other", Team: "web", Kind: ClaimBudget, Params: ClaimParams{Limit: 100}, Reason: "нужно", Status: ClaimPending, CreatedAt: now.Add(time.Second), ExpiresAt: now.Add(-time.Minute)}
	check(s.CreateClaim(ctx, c1))
	check(s.CreateClaim(ctx, c2))
	got1, err := s.ClaimByID(ctx, "c1")
	check(err)
	if got1.Params.Name != "ключ" || got1.Params.Models[0] != "m1" || got1.Params.Days != 5 || got1.Status != ClaimPending {
		t.Fatalf("заявка: %+v", got1)
	}
	if _, err := s.ClaimByID(ctx, "нет"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("неизвестная заявка: %v", err)
	}
	for f, want := range map[ClaimFilter]int{{}: 2, {Team: "core"}: 1, {UserID: "u2"}: 1, {Status: ClaimApproved}: 0, {Team: "core", UserID: "u2"}: 0} {
		list, err := s.ListClaims(ctx, f)
		check(err)
		if len(list) != want {
			t.Fatalf("заявки по отбору %+v: %d", f, len(list))
		}
	}
	// Просроченные заявки закрываются один раз.
	expired, err := s.ExpireClaims(ctx, now)
	check(err)
	if len(expired) != 1 || expired[0].ID != "c2" || expired[0].Status != ClaimExpired {
		t.Fatalf("просроченные заявки: %+v", expired)
	}
	if expired, _ := s.ExpireClaims(ctx, now); len(expired) != 0 {
		t.Fatal("заявка закрыта по сроку дважды")
	}
	// Решение принимается один раз.
	c1.Status, c1.DecidedBy, c1.DecidedAt, c1.Comment = ClaimApproved, "lead", &now, "да"
	check(s.DecideClaim(ctx, c1))
	c1.Status = ClaimRejected
	if err := s.DecideClaim(ctx, c1); !errors.Is(err, ErrConflict) {
		t.Fatalf("повторное решение: %v", err)
	}
	c2.Status = ClaimApproved
	if err := s.DecideClaim(ctx, c2); !errors.Is(err, ErrConflict) {
		t.Fatalf("решение по просроченной заявке: %v", err)
	}
	if got, _ := s.ClaimByID(ctx, "c1"); got.Status != ClaimApproved || got.DecidedBy != "lead" || got.Comment != "да" || got.DecidedAt == nil {
		t.Fatalf("решённая заявка: %+v", got)
	}
	check(s.AddClaimStep(ctx, ClaimStep{ID: "st1", ClaimID: "c1", Time: now, Actor: "dev", Action: "created"}))
	check(s.AddClaimStep(ctx, ClaimStep{ID: "st2", ClaimID: "c1", Time: now.Add(time.Second), Actor: "lead", Action: "approved", Comment: "да"}))
	steps, err := s.ClaimSteps(ctx, "c1")
	check(err)
	if len(steps) != 2 || steps[0].Action != "created" || steps[1].Comment != "да" {
		t.Fatalf("шаги: %+v", steps)
	}

	// Уведомления: повтор по признаку не создаётся, чужие не видны и не читаются.
	add := func(id, user, dedupe string, at time.Time) bool {
		t.Helper()
		created, err := s.AddNotice(ctx, Notice{ID: id, UserID: user, Time: at, Kind: "claim", Title: "т", Body: "б", Link: "/x", Dedupe: dedupe})
		check(err)
		return created
	}
	if !add("n1", "u1", "", now) || !add("n2", "u1", "", now.Add(time.Second)) || !add("n3", "u1", "d", now.Add(2*time.Second)) {
		t.Fatal("уведомление не создано")
	}
	if add("n4", "u1", "d", now.Add(3*time.Second)) {
		t.Fatal("уведомление с тем же признаком создано дважды")
	}
	if !add("n5", "u2", "d", now) {
		t.Fatal("признак повтора общий для разных пользователей")
	}
	list, err := s.ListNotices(ctx, "u1", 2, time.Time{})
	check(err)
	if len(list) != 2 || list[0].ID != "n3" || list[1].ID != "n2" {
		t.Fatalf("уведомления: %+v", list)
	}
	list, err = s.ListNotices(ctx, "u1", 10, list[1].Time)
	check(err)
	if len(list) != 1 || list[0].ID != "n1" {
		t.Fatalf("догрузка уведомлений: %+v", list)
	}
	unread := func(user string) int {
		t.Helper()
		n, err := s.UnreadNotices(ctx, user)
		check(err)
		return n
	}
	if unread("u1") != 3 || unread("u2") != 1 {
		t.Fatalf("непрочитанные: %d и %d", unread("u1"), unread("u2"))
	}
	check(s.ReadNotices(ctx, "u1", []string{"n1", "n5"}, now))
	if unread("u1") != 2 || unread("u2") != 1 {
		t.Fatalf("после прочтения: %d и %d", unread("u1"), unread("u2"))
	}
	check(s.ReadNotices(ctx, "u1", nil, now))
	if unread("u1") != 0 || unread("u2") != 1 {
		t.Fatalf("после «прочитать все»: %d и %d", unread("u1"), unread("u2"))
	}

	// Учёт кэша.
	check(s.AddCacheStat(ctx, now, "m1", false, 0))
	check(s.AddCacheStat(ctx, now, "m1", true, 1.5))
	check(s.AddCacheStat(ctx, now, "m1", true, 0.5))
	check(s.AddCacheStat(ctx, now, "m2", false, 0))
	days, err := s.CacheStats(ctx, now.AddDate(0, 0, -1))
	check(err)
	var m1 CacheDay
	for _, d := range days {
		if d.Model == "m1" {
			m1 = d
		}
	}
	if len(days) != 2 || m1.Hits != 2 || m1.Misses != 1 || m1.Saved != 2 || m1.Day != now.Format("2006-01-02") {
		t.Fatalf("учёт кэша: %+v", days)
	}

	// Удаление пользователя убирает его профиль, а ключи остаются в журнале.
	check(s.DeleteUser(ctx, "u1"))
	if p, _ := s.Profile(ctx, "u1"); p.TOTPEnabled {
		t.Fatal("профиль пережил удаление пользователя")
	}
	if keys, _ := s.KeysOfUser(ctx, "u1"); len(keys) != 0 {
		t.Fatalf("ключи удалённого пользователя: %+v", keys)
	}
}
