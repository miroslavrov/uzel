-- Команда пользователя панели: руководитель команды видит и меняет только её данные.
alter table users add column team text not null default '';
create index requests_team_time on requests(team, time desc);
