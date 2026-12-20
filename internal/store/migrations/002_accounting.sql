alter table keys
    add column team    text not null default '',
    add column project text not null default '',
    add column rpm     integer not null default 0;

-- Владелец, команда и проект копируются в запись журнала на момент запроса:
-- отчёты за прошлые периоды не меняются при правке ключа.
alter table requests
    add column owner   text not null default '',
    add column team    text not null default '',
    add column project text not null default '';

create table budgets (
    id          text primary key,
    scope       text not null,
    subject     text not null default '',
    period      text not null,
    limit_rub   double precision not null,
    created_at  timestamptz not null default now()
);
