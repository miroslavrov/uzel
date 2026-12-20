-- Учётные записи панели. Пароль хранится в виде хеша bcrypt.
create table users (
    id            text primary key,
    login         text not null,
    name          text not null default '',
    role          text not null,
    password_hash text not null,
    disabled      boolean not null default false,
    created_at    timestamptz not null default now()
);
-- Логин не зависит от регистра букв.
create unique index users_login on users(lower(login));

-- Сеансы: один сеанс — один токен обновления. Хранится только хеш токена.
create table sessions (
    id         text primary key,
    user_id    text not null references users(id) on delete cascade,
    hash       text not null unique,
    created_at timestamptz not null default now(),
    expires_at timestamptz not null
);
create index sessions_user on sessions(user_id);

-- Документы настроек, которые меняют из панели: перечень поставщиков и
-- моделей, параметры отказоустойчивости. Версия растёт при каждом изменении;
-- запись с устаревшей версией отклоняется.
create table settings (
    name       text primary key,
    value      jsonb not null,
    version    integer not null,
    updated_at timestamptz not null default now()
);

-- Действия в панели: кто, что и когда изменил.
create table events (
    id     text primary key,
    time   timestamptz not null default now(),
    actor  text not null,
    action text not null,
    target text not null default '',
    status integer not null default 0
);
create index events_time on events(time desc);
