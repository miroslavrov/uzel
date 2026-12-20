#!/usr/bin/env python3
"""Рисунки пояснительной записки: graphviz (dot) и matplotlib. Запуск: python3 risunki.py"""
import json, pathlib, subprocess
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.patches import Rectangle, FancyArrowPatch

SRC = pathlib.Path(__file__).parent
OUT = SRC.parent / "zapiska" / "ris"
OUT.mkdir(parents=True, exist_ok=True)
FONT = "Liberation Sans"
plt.rcParams["font.family"] = FONT


def dot(name, body, engine="dot"):
    src = 'digraph G {\n graph [fontname="%s", dpi=200, bgcolor=white, pad=0.2];\n node [fontname="%s", fontsize=11];\n edge [fontname="%s", fontsize=9];\n%s\n}\n' % (FONT, FONT, FONT, body)
    subprocess.run([engine, "-Tpng", "-o", str(OUT / (name + ".png"))], input=src.encode(), check=True)


def usecase():
    actors = {"dev": "Сотрудник\\n(инструмент, ключ,\\nличный кабинет)", "lead": "Руководитель\\nкоманды", "sec": "Офицер\\nбезопасности", "adm": "Администратор", "view": "Наблюдатель"}
    uc = {
        "u1": "Отправить запрос к модели", "u2": "Просмотреть обзор и журнал", "u3": "Выпустить ключ",
        "u4": "Отозвать ключ", "u5": "Задать бюджет", "u6": "Изменить политику проверки",
        "u7": "Настроить поставщиков, модели\\nи резервные цепочки", "u8": "Управлять учётными записями",
        "u9": "Просмотреть перечень действий",
        "u10": "Смотреть аналитику,\\nнастроить оповещения", "u11": "Пригласить сотрудника,\\nрешить по заявке",
        "u12": "Работать в личном кабинете:\\nсвои ключи, расход, запросы", "u13": "Подать заявку на ключ,\\nмодель, предел, бюджет",
    }
    links = [("dev", "u1"), ("dev", "u12"), ("dev", "u13"), ("lead", "u10"), ("lead", "u11"), ("sec", "u10"), ("adm", "u10"), ("adm", "u11"), ("lead", "u2"), ("lead", "u3"), ("lead", "u4"), ("lead", "u5"),
             ("sec", "u2"), ("sec", "u4"), ("sec", "u6"), ("sec", "u9"),
             ("adm", "u2"), ("adm", "u3"), ("adm", "u4"), ("adm", "u5"), ("adm", "u6"), ("adm", "u7"), ("adm", "u8"), ("adm", "u9"),
             ("view", "u2")]
    b = ' rankdir=LR; nodesep=0.25; ranksep=1.6;\n'
    for k in ("dev", "lead", "sec"):
        b += ' %s [shape=box, style=rounded, label="%s"];\n' % (k, actors[k])
    b += ' subgraph cluster_s { label="Шлюз «Узел»"; style=solid; color=gray40;\n'
    for k, v in uc.items():
        b += '  %s [shape=ellipse, label="%s"];\n' % (k, v)
    b += ' }\n'
    for k in ("adm", "view"):
        b += ' %s [shape=box, style=rounded, label="%s"];\n' % (k, actors[k])
    for a, u in links:
        if a in ("adm", "view"):
            b += ' %s -> %s [dir=none];\n' % (u, a)
        else:
            b += ' %s -> %s [dir=none];\n' % (a, u)
    dot("usecase", b)


def components():
    b = ''' rankdir=LR; nodesep=0.35; ranksep=0.7; node [shape=box];
 tools [label="Инструменты\\nIDE, агенты, скрипты"];
 panel [label="Панель управления\\nReact, TypeScript"];
 subgraph cluster_in { label="Контур организации (внутренняя сеть)"; color=gray40;
  lb [label="Балансировщик\\nnginx"];
  g1 [label="Шлюз, экземпляр 1\\nGo"]; g2 [label="Шлюз, экземпляр 2\\nGo"];
  pg [shape=cylinder, label="PostgreSQL\\nключи, политика, журнал,\\nсвёртка, заявки, настройки"];
  rd [shape=cylinder, label="Redis\\nпределы, расходы,\\nкэш ответов"];
  lm [label="Локальная модель\\n(ответы и детектор)"];
  eg [label="Компонент исходящих\\nсоединений\\n(список адресов)"];
  pr [label="Prometheus"];
 }
 ext [label="Внешние модели", style=dashed];
 hook [label="Получатель\\nоповещений (веб-хук)", style=dashed];
 eg -> hook [label="подпись HMAC"];
 g1 -> pg [label="блокировка ведущего", style=dotted, constraint=false];
 tools -> lb [label="/v1/*, виртуальный ключ"]; panel -> lb [label="/admin/api/*, JWT"];
 lb -> g1; lb -> g2;
 g1 -> pg; g2 -> pg; g1 -> rd; g2 -> rd; g1 -> lm; g2 -> lm; g1 -> eg; g2 -> eg;
 pr -> g1 [style=dashed, label="/metrics"]; pr -> g2 [style=dashed];
 eg -> ext [label="только разрешённые адреса"];
'''
    dot("komponenty", b)


def er():
    def tbl(name, title, rows):
        r = "".join('<tr><td align="left">%s</td><td align="left">%s</td></tr>' % x for x in rows)
        return ' %s [shape=plain, label=<<table border="1" cellborder="0" cellspacing="0" cellpadding="3"><tr><td colspan="2" bgcolor="gray85"><b>%s</b></td></tr>%s</table>>];\n' % (name, title, r)
    b = ' rankdir=LR; nodesep=0.5; ranksep=1.0; node [fontsize=10];\n'
    b += tbl("users", "users — учётные записи", [("PK id", "text"), ("login", "text, уникален"), ("name", "text"), ("role", "text"), ("team", "text"), ("password_hash", "text (bcrypt)"), ("disabled", "boolean"), ("created_at", "timestamptz")])
    b += tbl("sessions", "sessions — сеансы", [("PK id", "text"), ("FK user_id", "text"), ("hash", "text, уникален"), ("created_at", "timestamptz"), ("expires_at", "timestamptz")])
    b += tbl("keys", "keys — виртуальные ключи", [("PK id", "text"), ("name, owner", "text"), ("team, project", "text"), ("prefix", "text"), ("hash", "text (SHA-256), уникален"), ("models", "text[]"), ("rpm", "integer"), ("created_at", "timestamptz"), ("expires_at, revoked_at", "timestamptz")])
    b += tbl("requests", "requests — журнал запросов", [("PK id", "text"), ("time", "timestamptz"), ("key_id, key_name", "text"), ("owner, team, project", "text"), ("api", "text"), ("model_requested, model_used", "text"), ("zone, decision, reason", "text"), ("findings", "jsonb"), ("policy_version", "integer"), ("status, error", "integer, text"), ("tokens_in, tokens_out", "integer"), ("cost", "double precision"), ("duration_ms", "integer"), ("stream, fallback", "boolean")])
    b += tbl("policies", "policies — версии политики", [("PK version", "integer"), ("body", "jsonb"), ("author", "text"), ("created_at", "timestamptz")])
    b += tbl("budgets", "budgets — бюджеты", [("PK id", "text"), ("scope", "text"), ("subject", "text"), ("period", "text"), ("limit_rub", "double precision"), ("created_at", "timestamptz")])
    b += tbl("settings", "settings — настройки", [("PK name", "text"), ("value", "jsonb"), ("version", "integer"), ("updated_at", "timestamptz")])
    b += tbl("events", "events — действия в панели", [("PK id", "text"), ("time", "timestamptz"), ("actor", "text"), ("action, target", "text"), ("status", "integer")])
    b += tbl("rollup", "request_rollup — почасовая свёртка", [("PK hour, team, project,", ""), ("key_id, model, provider,", "text"), ("zone, decision", ""), ("requests, errors, tokens", "bigint"), ("cost", "double precision"), ("duration_hist, ttfb_hist", "bigint[]")])
    b += tbl("arules", "alert_rules — правила оповещений", [("PK id", "text"), ("kind, team, scope", "text"), ("threshold", "double precision"), ("window_min, cooldown_min", "integer"), ("webhook_url", "text")])
    b += tbl("aevents", "alert_events — срабатывания", [("PK id", "text"), ("FK rule_id", "text"), ("fired_at", "timestamptz"), ("value, threshold", "double precision"), ("dedup_key", "text, уникален"), ("delivery, attempts", "text, integer")])
    b += tbl("profiles", "user_profiles — профиль", [("PK FK user_id", "text"), ("must_change", "boolean"), ("totp_secret, totp_enabled", "text, boolean"), ("backup_codes", "text[]"), ("models, max_rpm, max_keys", "")])
    b += tbl("invites", "invites — приглашения", [("PK id", "text"), ("FK user_id", "text"), ("hash", "text"), ("expires_at, used_at", "timestamptz")])
    b += tbl("claims", "claims — заявки", [("PK id", "text"), ("FK user_id", "text"), ("team, kind, status", "text"), ("params", "jsonb"), ("reason, comment", "text"), ("decided_by, decided_at", "")])
    b += tbl("steps", "claim_steps — история заявки", [("PK id", "text"), ("FK claim_id", "text"), ("time", "timestamptz"), ("actor, action, comment", "text")])
    b += tbl("notices", "notices — уведомления", [("PK id", "text"), ("FK user_id", "text"), ("kind, title, link", "text"), ("read_at", "timestamptz")])
    b += ' users -> profiles [label="1 : 1", arrowhead=none];\n users -> invites [label="1 : N", arrowhead=crow];\n users -> claims [label="1 : N", arrowhead=crow];\n claims -> steps [label="1 : N", arrowhead=crow];\n users -> notices [label="1 : N", arrowhead=crow];\n'
    b += ' users -> keys [label="1 : N\\n(user_id)", arrowhead=crow];\n arules -> aevents [label="1 : N", arrowhead=crow];\n requests -> rollup [label="свёртка по часам", style=dashed];\n'
    b += ' users -> sessions [label="1 : N", arrowhead=crow];\n keys -> requests [label="1 : N", arrowhead=crow];\n'
    b += ' policies -> requests [label="1 : N\\n(policy_version)", arrowhead=crow, style=dashed];\n'
    b += ' users -> events [label="1 : N\\n(actor)", arrowhead=crow, style=dashed];\n'
    b += ' keys -> budgets [label="scope, subject", arrowhead=none, style=dotted];\n'
    b += ' {rank=same; settings; budgets}\n'
    dot("er", b)


def breaker():
    b = ''' rankdir=LR; node [shape=box, style=rounded];
 s [shape=point, width=0.15];
 c [label="Замкнут\\n(модель работает)"]; o [label="Разомкнут\\n(запросы не отправляются)"]; h [label="Проба\\n(один запрос)"];
 s -> c; c -> o [label="5 сбоев подряд"]; o -> h [label="прошло 30 с"]; h -> c [label="успех"]; h -> o [label="сбой"];
 c -> c [label="успех: счётчик сброшен"];
'''
    dot("predohranitel", b)


def packages():
    # Рёбра соответствуют выводу go list -f '{{.Imports}}' ./... (только пакеты проекта).
    b = ''' rankdir=TB; nodesep=0.3; ranksep=0.7; node [shape=box, fontsize=10];
 cmd [label="cmd/uzel"]; gw [label="gateway\\nмаршруты, порядок обработки, панель", style=bold];
 subgraph cluster_a { label="Вход"; color=gray50; chat; anthropic; auth; limits; }
 subgraph cluster_b { label="Проверка"; color=gray50; check; rules; detect; policy; mask; }
 subgraph cluster_c { label="Модели"; color=gray50; catalog; models; breaker; }
 subgraph cluster_d { label="Данные и эксплуатация"; color=gray50; store; journal; analytics; metrics; config; }
 egress [label="cmd/uzel-egress\\negress"]; eval [label="cmd/uzel-eval\\neval"];
 cmd -> gw; cmd -> config; config -> gw [style=dashed];
 gw -> chat; gw -> anthropic; gw -> auth; gw -> limits;
 gw -> check; gw -> mask; gw -> policy; gw -> catalog; gw -> models; gw -> breaker; gw -> store; gw -> journal; gw -> metrics; gw -> analytics; analytics -> store; analytics -> egress;
 check -> chat; check -> rules; check -> policy; check -> mask; mask -> rules; policy -> rules; detect -> models;
 catalog -> models; journal -> store; store -> policy; eval -> gw; eval -> check;
'''
    dot("pakety", b)


def decision():
    b = ''' node [shape=box]; nodesep=0.4; ranksep=0.45;
 a [label="Сообщения запроса\\n(включая результаты инструментов)"];
 b [label="Жёсткие правила\\nпо каждому новому сообщению"];
 e1 [shape=diamond, label="Сбой\\nпроверки?"];
 f [label="Действие «при ошибке»:\\nлокальная модель или отказ"];
 d1 [shape=diamond, label="Детектор может\\nужесточить решение?"];
 c [label="Детектор: вопрос\\nлокальной модели"];
 p [label="Политика: самое строгое\\nдействие по всем находкам"];
 d2 [shape=diamond, label="Действие"];
 x [label="Внешняя модель"]; m [label="Маскирование,\\nповторная проверка,\\nвнешняя модель"]; l [label="Локальная модель"]; r [label="Отказ 403\\nс причиной"];
 a -> b -> e1; e1 -> f [label="да"]; e1 -> d1 [label="нет"]; d1 -> c [label="да"]; d1 -> p [label="нет"]; c -> p;
 p -> d2; d2 -> x [label="external"]; d2 -> m [label="mask"]; d2 -> l [label="local"]; d2 -> r [label="block"];
 {rank=same; x; m; l; r}
'''
    dot("reshenie", b)


def sequence():
    parts = ["Клиент", "Шлюз", "Redis", "Проверка", "Модель", "Очередь\nжурнала"]
    steps = [
        (0, 1, "запрос с виртуальным ключом"), (1, 1, "ключ: память экземпляра или база"),
        (1, 2, "предел запросов в минуту"), (1, 3, "правила, при необходимости детектор"),
        (3, 1, "находки по классам данных"), (1, 1, "решение по политике"),
        (1, 2, "расход по бюджетам (для внешней модели)"), (1, 4, "пересылка: повторы, резервная цепочка"),
        (4, 1, "ответ, в том числе потоковый"), (1, 0, "ответ, метки заменены значениями"),
        (1, 2, "расход увеличен"), (1, 5, "запись журнала без текста запроса"),
    ]
    fig, ax = plt.subplots(figsize=(10, 7.2))
    xs = [i * 2.0 for i in range(len(parts))]
    top = len(steps) + 1
    for x, p in zip(xs, parts):
        ax.add_patch(Rectangle((x - 0.6, top), 1.2, 0.9, fill=False, lw=1.2))
        ax.text(x, top + 0.45, p, ha="center", va="center", fontsize=10)
        ax.plot([x, x], [0.3, top], ls="--", lw=0.8, color="gray")
    for i, (a, b, t) in enumerate(steps):
        y = top - 0.8 - i * 0.95
        if a == b:
            ax.add_patch(FancyArrowPatch((xs[a], y + 0.12), (xs[a], y - 0.22), connectionstyle="arc3,rad=-1.6", arrowstyle="->", mutation_scale=10, lw=1))
            ax.text(xs[a] + 0.45, y - 0.05, t, ha="left", va="center", fontsize=9)
        else:
            ax.annotate("", xy=(xs[b], y), xytext=(xs[a], y), arrowprops=dict(arrowstyle="->", lw=1, ls="--" if b < a else "-"))
            ax.text((xs[a] + xs[b]) / 2, y + 0.12, t, ha="center", va="bottom", fontsize=9)
    ax.set_xlim(-1, xs[-1] + 1); ax.set_ylim(0, top + 1.1); ax.axis("off")
    fig.savefig(OUT / "posledovatelnost.png", dpi=200, bbox_inches="tight"); plt.close(fig)


def economics(r):
    # сетевой график
    ev = r["events"]; per = 6
    b = ' splines=true; node [shape=circle, fontsize=10, width=0.85, fixedsize=true];\n'
    for i, e in enumerate(ev):
        row, col = divmod(i, per)
        x = col if row % 2 == 0 else per - 1 - col
        b += ' e%d [label="%d\\n%g | %g", pos="%g,%g!"];\n' % (e["n"], e["n"], e["early"], e["late"], x * 1.55, -row * 1.45)
    for w in r["works"]:
        b += ' e%d -> e%d [label=" %g ", penwidth=%s];\n' % (w["from"], w["to"], w["T"], "2.2" if w["critical"] else "1")
    dot("setevoy-grafik", b, "neato")
    # диаграмма Ганта
    fig, ax = plt.subplots(figsize=(8, 5.6))
    ws = r["works"]
    for i, w in enumerate(ws):
        ax.barh(i, w["T"], left=w["start"], color="0.35" if w["critical"] else "0.7", edgecolor="black", lw=0.5)
        ax.text(w["start"] + w["T"] + 4, i, "%g ч" % w["T"], va="center", fontsize=8)
    ax.set_yticks(range(len(ws))); ax.set_yticklabels(["%d. %s" % (w["n"], w["short"]) for w in ws], fontsize=9)
    ax.invert_yaxis(); ax.set_xlabel("Время от начала работ, ч"); ax.grid(axis="x", lw=0.3)
    fig.savefig(OUT / "gant.png", dpi=200, bbox_inches="tight"); plt.close(fig)


def room(r):
    L = r["light"]; A, B = L["A"], L["B"]
    for name, lamps in (("pomeshchenie", False), ("svetilniki", True)):
        fig, ax = plt.subplots(figsize=(7, 7 * B / A + 0.6))
        ax.add_patch(Rectangle((0, 0), A, B, fill=False, lw=2))
        ax.plot([A * 0.25, A * 0.6], [B, B], lw=5, color="0.6"); ax.text(A * 0.425, B + 0.08, "окно", ha="center", fontsize=9)
        ax.plot([A, A], [0.3, 1.2], lw=5, color="white"); ax.plot([A, A - 0.0], [0.3, 0.3], lw=1, color="black"); ax.text(A + 0.05, 0.75, "дверь", fontsize=9, va="center")
        ax.add_patch(Rectangle((A * 0.22, B - 0.75), 1.4, 0.65, fill=False, lw=1, ls="-")); ax.text(A * 0.22 + 0.7, B - 0.42, "рабочий стол,\nкомпьютер", ha="center", va="center", fontsize=8)
        ax.add_patch(Rectangle((0.08, 0.3), 0.4, 1.4, fill=False, lw=1)); ax.text(0.28, 1.0, "стеллаж", rotation=90, ha="center", va="center", fontsize=8)
        if lamps:
            for (x, y) in L["positions"]:
                ax.add_patch(Rectangle((x - L["lsv"] / 2, y - 0.09), L["lsv"], 0.18, fill=True, color="0.45"))
            ys = sorted({p[1] for p in L["positions"]})
            for y in ys:
                ax.plot([0, A], [y, y], ls=":", lw=0.6, color="gray")
            ax.text(A / 2, ys[0] - 0.28, "ряды светильников: %s м от стены, между рядами %s м" % (("%.2f" % ys[0]).replace(".", ","), ("%.2f" % (ys[1] - ys[0])).replace(".", ",") if len(ys) > 1 else "—"), ha="center", fontsize=8)
        ax.annotate("", xy=(A, -0.25), xytext=(0, -0.25), arrowprops=dict(arrowstyle="<->")); ax.text(A / 2, -0.42, "A = %g м" % A, ha="center", fontsize=9)
        ax.annotate("", xy=(-0.25, B), xytext=(-0.25, 0), arrowprops=dict(arrowstyle="<->")); ax.text(-0.42, B / 2, "B = %g м" % B, va="center", rotation=90, fontsize=9)
        ax.set_xlim(-0.7, A + 0.7); ax.set_ylim(-0.6, B + 0.35); ax.set_aspect("equal"); ax.axis("off")
        fig.savefig(OUT / (name + ".png"), dpi=200, bbox_inches="tight"); plt.close(fig)


if __name__ == "__main__":
    usecase(); components(); er(); breaker(); packages(); decision(); sequence()
    res = SRC / "raschet.json"
    if res.exists():
        r = json.loads(res.read_text(encoding="utf-8")); economics(r); room(r)
    print("рисунки:", ", ".join(sorted(p.name for p in OUT.glob("*.png"))))
