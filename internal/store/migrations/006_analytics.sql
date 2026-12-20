-- Аналитика, сеансы, метки запросов и оповещения.

-- Сведения о запросе, нужные аналитике. Содержание запроса и ответа
-- по-прежнему не хранится: сеанс и метки клиент передаёт заголовками.
alter table requests add column session text not null default '';
alter table requests add column tags jsonb not null default '{}';
alter table requests add column provider text not null default '';
alter table requests add column ttfb_ms integer not null default 0;
alter table requests add column upstream_ms integer not null default 0;
alter table requests add column breaker_open boolean not null default false;

-- Постраничная выдача журнала идёт по паре (время, идентификатор).
create index requests_time_id on requests(time desc, id desc);
create index requests_team_time_id on requests(team, time desc, id desc);
create index requests_project_time on requests(project, time desc);
create index requests_model_time on requests((coalesce(nullif(model_used, ''), model_requested)), time desc);
create index requests_decision_time on requests(decision, time desc);
create index requests_failed_time on requests(time desc) where status >= 400;
create index requests_session_time on requests(session, time) where session <> '';
create index requests_tags on requests using gin (tags jsonb_path_ops);
create index requests_findings on requests using gin (findings jsonb_path_ops);
create index requests_id_prefix on requests(id text_pattern_ops);

-- Почасовая свёртка журнала. Задержки хранятся гистограммами с общими
-- границами корзин, поэтому строки складываются, а процентили считаются
-- по сумме за любой период и разрез.
create table request_rollup (
    hour         timestamptz not null,
    team         text not null,
    project      text not null,
    key_id       text not null,
    key_name     text not null,
    model        text not null,
    provider     text not null,
    zone         text not null,
    decision     text not null,
    requests     bigint not null,
    errors       bigint not null,
    rejected     bigint not null,
    tokens_in    bigint not null,
    tokens_out   bigint not null,
    cost         double precision not null,
    fallbacks    bigint not null,
    breaker_open bigint not null,
    answered     bigint not null,
    streams      bigint not null,
    upstreamed   bigint not null,
    duration_sum bigint not null,
    ttfb_sum     bigint not null,
    overhead_sum bigint not null,
    with_findings bigint not null,
    f_secret     bigint not null,
    f_personal   bigint not null,
    f_internal   bigint not null,
    f_document   bigint not null,
    duration_hist bigint[] not null,
    ttfb_hist     bigint[] not null,
    overhead_hist bigint[] not null,
    primary key (hour, team, project, key_id, model, provider, zone, decision)
);
create index request_rollup_team_hour on request_rollup(team, hour);

-- До какого часа свёртка построена.
create table rollup_state (
    id      boolean primary key default true check (id),
    through timestamptz not null
);

create table alert_rules (
    id             text primary key,
    name           text not null,
    kind           text not null,
    enabled        boolean not null default true,
    team           text not null default '',
    scope          text not null default '',
    subject        text not null default '',
    period         text not null default '',
    model          text not null default '',
    threshold      double precision not null,
    window_min     integer not null default 0,
    min_requests   integer not null default 0,
    cooldown_min   integer not null default 0,
    webhook_url    text not null default '',
    webhook_secret text not null default '',
    created_at     timestamptz not null default now(),
    created_by     text not null default ''
);

-- История срабатываний. dedup_key не даёт одному правилу сработать дважды
-- за один период, даже если оценку случайно выполнят два экземпляра.
create table alert_events (
    id           text primary key,
    rule_id      text not null,
    rule_name    text not null,
    kind         text not null,
    team         text not null default '',
    fired_at     timestamptz not null,
    subject      text not null default '',
    value        double precision not null,
    threshold    double precision not null,
    message      text not null,
    dedup_key    text not null unique,
    delivery     text not null default 'none',
    attempts     integer not null default 0,
    next_attempt timestamptz,
    last_error   text not null default '',
    delivered_at timestamptz
);
create index alert_events_fired on alert_events(fired_at desc, id desc);
create index alert_events_pending on alert_events(next_attempt) where delivery = 'pending';
