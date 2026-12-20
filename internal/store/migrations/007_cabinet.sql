-- Личный кабинет сотрудника, заявки, уведомления и учёт кэша ответов.

-- Сведения о входе и пределы сотрудника. Запись создаётся при первой
-- необходимости: у прежних учётных записей её нет, и это допустимо.
create table user_profiles (
    user_id      text primary key references users(id) on delete cascade,
    must_change  boolean not null default false,   -- пароль временный, его нужно сменить
    totp_secret  text not null default '',         -- секрет второго фактора (зашифрован, если задан ключ шлюза)
    totp_enabled boolean not null default false,
    totp_step    bigint not null default 0,        -- последний принятый шаг времени: код нельзя ввести дважды
    backup_codes text[] not null default '{}',     -- хеши резервных кодов
    models       text[] not null default '{}',     -- модели, разрешённые сотруднику; пусто — все
    max_rpm      integer not null default 0,       -- наибольший предел ключа; 0 — без ограничения
    max_keys     integer not null default 0,       -- сколько действующих ключей сотрудник выпускает сам
    password_at  timestamptz
);

-- Одноразовые ссылки-приглашения. Хранится только хеш токена.
create table invites (
    id         text primary key,
    user_id    text not null references users(id) on delete cascade,
    hash       text not null unique,
    created_by text not null default '',
    created_at timestamptz not null default now(),
    expires_at timestamptz not null,
    used_at    timestamptz
);
create index invites_user on invites(user_id);

-- Сведения о сеансе входа для списка «мои сеансы».
alter table sessions add column agent text not null default '';
alter table sessions add column ip text not null default '';
alter table sessions add column started_at timestamptz;

-- Владелец ключа — учётная запись сотрудника. У прежних ключей владельца нет,
-- они работают как раньше. Ключ, подписанный логином существующего сотрудника,
-- привязывается к нему.
alter table keys add column user_id text references users(id) on delete set null;
create index keys_user on keys(user_id) where user_id is not null;
update keys k set user_id = u.id from users u where k.owner <> '' and lower(k.owner) = lower(u.login) and u.role = 'developer';

-- Заявки сотрудников. Содержимое запросов к моделям сюда не попадает.
create table claims (
    id         text primary key,
    user_id    text not null references users(id) on delete cascade,
    login      text not null,
    team       text not null default '',
    kind       text not null,                 -- key, model, rpm, budget
    params     jsonb not null default '{}',
    reason     text not null,
    status     text not null,                 -- pending, approved, rejected, cancelled, expired
    created_at timestamptz not null default now(),
    expires_at timestamptz not null,
    decided_by text not null default '',
    decided_at timestamptz,
    comment    text not null default '',
    result     text not null default ''
);
create index claims_user on claims(user_id, created_at desc);
create index claims_team on claims(team, status, created_at desc);

-- Шаги заявки: подана, одобрена, отклонена, отозвана, истекла.
create table claim_steps (
    id       text primary key,
    claim_id text not null references claims(id) on delete cascade,
    time     timestamptz not null default now(),
    actor    text not null,
    action   text not null,
    comment  text not null default ''
);
create index claim_steps_claim on claim_steps(claim_id, time);

-- Уведомления в панели. Поле dedupe не даёт создать одно и то же
-- уведомление дважды (например, о 80 % бюджета за тот же период).
create table notices (
    id      text primary key,
    user_id text not null references users(id) on delete cascade,
    time    timestamptz not null default now(),
    kind    text not null,
    title   text not null,
    body    text not null default '',
    link    text not null default '',
    dedupe  text,
    read_at timestamptz
);
create index notices_user on notices(user_id, time desc);
create unique index notices_dedupe on notices(user_id, dedupe) where dedupe is not null;

-- Учёт кэша ответов по дням и моделям: только счётчики, без содержимого.
create table cache_stats (
    day    date not null,
    model  text not null,
    hits   bigint not null default 0,
    misses bigint not null default 0,
    saved  double precision not null default 0,
    primary key (day, model)
);
