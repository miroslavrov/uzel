create table keys (
    id          text primary key,
    name        text not null,
    owner       text not null default '',
    prefix      text not null,
    hash        text not null unique,
    models      text[] not null default '{}',
    created_at  timestamptz not null default now(),
    expires_at  timestamptz,
    revoked_at  timestamptz
);

create table policies (
    version     integer primary key,
    body        jsonb not null,
    author      text not null default '',
    created_at  timestamptz not null default now()
);

-- Журнал запросов. Содержимое запросов и ответов не хранится:
-- только решение, причина и координаты срабатываний.
create table requests (
    id               text primary key,
    time             timestamptz not null,
    key_id           text not null,
    key_name         text not null,
    api              text not null,
    model_requested  text not null,
    model_used       text not null,
    zone             text not null,
    decision         text not null,
    reason           text not null,
    findings         jsonb not null default '[]',
    policy_version   integer not null,
    status           integer not null,
    error            text not null default '',
    tokens_in        integer not null default 0,
    tokens_out       integer not null default 0,
    cost             double precision not null default 0,
    duration_ms      integer not null default 0,
    stream           boolean not null default false,
    fallback         boolean not null default false
);

create index requests_time_idx on requests (time desc);
create index requests_key_time_idx on requests (key_id, time desc);
