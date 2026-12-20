import { AlertTriangle, ArrowRight, CircleAlert, Coins, Info, KeyRound, MessagesSquare, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { Card, ErrorNote, Page, Pill, Section, Segmented } from "../../components/kit";
import { Loading } from "./ui";
import { cabinet, type Day, type Decision, type OwnBudget, type Summary, type Warning } from "../../lib/api";
import { classLabel, classes, decisionLabel, decisions } from "../../lib/labels";
import { useSession } from "../../lib/session";
import { useData } from "../../lib/useData";
import { cn, fmtDay, num, plural, rub, short } from "../../lib/utils";
import "./cabinet.css";
import { Ring, Stat, Tip } from "./ui";

const periods = [
  { value: "7", label: "7 дней" },
  { value: "30", label: "30 дней" },
  { value: "90", label: "90 дней" },
];

const budgetTone = (p: number) => (p >= 100 ? "var(--block)" : p >= 80 ? "var(--waiting)" : "var(--brand)");

export function CabinetHome() {
  const { user } = useSession();
  const [days, setDays] = useState("30");
  const s = useData(() => cabinet.summary(Number(days)), [days]);

  return (
    <Page
      wide
      title={`Здравствуйте, ${user.name || user.login}`}
      description="Ваш расход, остаток бюджета и решения шлюза по вашим запросам. Здесь видно только то, что относится к вашей учётной записи."
      actions={<Segmented label="Период" value={days} onChange={setDays} items={periods} />}
    >
      <ErrorNote>{s.error}</ErrorNote>
      {!s.data ? !s.error && <Loading /> : <Body data={s.data} />}
    </Page>
  );
}

function Body({ data }: { data: Summary }) {
  const t = data.stats.total;
  const blocked = data.stats.decisions.block ?? 0;
  return (
    <>
      {data.warnings.length > 0 && <Warnings list={data.warnings} />}

      <div className="stagger grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="Расход за период" value={rub(t.cost)} hint={`${short(t.tokens_in + t.tokens_out)} токенов`} icon={<Coins />} tone="var(--brand)" />
        <Stat label="Запросы" value={num(t.requests)} hint={t.requests ? `в среднем ${rub(t.cost / t.requests)} за запрос` : "запросов пока не было"} icon={<MessagesSquare />} tone="var(--mask)" />
        <Stat label="Отклонено" value={num(blocked)} hint={blocked ? "причины — в разделе «Мои запросы»" : "политика ничего не отклонила"} icon={<ShieldCheck />} tone={blocked ? "var(--block)" : "var(--local)"} />
        <Stat
          label="Действующие ключи"
          value={num(data.keys_active)}
          hint={data.claims_pending ? `${data.claims_pending} ${plural(data.claims_pending, "заявка ждёт", "заявки ждут", "заявок ждут")} решения` : `всего выпущено ${data.keys_total}`}
          icon={<KeyRound />}
          tone="var(--local)"
        />
      </div>

      <Section title="Бюджет" description="Бюджет ограничивает расход на внешние модели. Локальные модели работают и после его исчерпания.">
        {data.budgets.length === 0 ? (
          <Card className="px-4 py-5 text-13 text-muted-foreground">
            Личный бюджет не задан: расход ограничен только бюджетом команды и установки. Попросить личный бюджет можно{" "}
            <Link to="/cabinet/claims" className="text-brand hover:underline">
              заявкой
            </Link>
            .
          </Card>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2">
            {data.budgets.map((b) => (
              <BudgetCard key={b.id} b={b} />
            ))}
          </div>
        )}
      </Section>

      <Section title="Расход по дням" description="Столбец — расход за день; цвета показывают, куда шлюз направил запросы.">
        <Card className="p-4">
          <DayChart days={fillDays(data.stats.days, data.days)} />
        </Card>
      </Section>

      <div className="grid gap-8 lg:grid-cols-2">
        <Section title="Решения шлюза">
          <Card className="divide-y divide-border">
            {decisions.map((d) => (
              <Share key={d} label={decisionLabel[d]} value={data.stats.decisions[d] ?? 0} total={t.requests} tone={`var(--${d})`} to={`/cabinet/requests?decision=${d}`} />
            ))}
          </Card>
        </Section>
        <Section title="Что находили в запросах">
          <Card className="divide-y divide-border">
            {classes.map((c) => (
              <Share key={c} label={classLabel[c]} value={data.stats.classes[c] ?? 0} total={t.requests} tone="var(--waiting)" />
            ))}
          </Card>
        </Section>
      </div>

      <div className="grid gap-8 lg:grid-cols-2">
        <Section title="Активность" description="Число запросов по дням.">
          <Card className="p-4">
            <Calendar days={fillDays(data.stats.days, data.days)} />
          </Card>
        </Section>
        <Section title="Расход по моделям">
          <Card className="divide-y divide-border">
            {data.stats.models.length === 0 && <div className="px-4 py-5 text-13 text-muted-foreground">За период запросов не было.</div>}
            {data.stats.models.slice(0, 6).map((m) => (
              <Share key={m.name} label={<span className="font-mono text-13">{m.name}</span>} value={m.cost} total={t.cost} tone="var(--brand)" format={rub} extra={`${num(m.requests)} ${plural(m.requests, "запрос", "запроса", "запросов")}`} />
            ))}
          </Card>
        </Section>
      </div>

      <Section title="Что вам разрешено" description="Пределы задаёт руководитель или администратор. Расширить их можно заявкой.">
        <Card className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center">
          <div className="min-w-0 flex-1 space-y-2">
            <div className="flex flex-wrap gap-1">{data.limits.models?.length ? data.limits.models.map((m) => <Pill key={m}>{m}</Pill>) : <span className="text-13 text-muted-foreground">Ни одна модель пока не разрешена.</span>}</div>
            <div className="text-13 text-muted-foreground">
              {data.limits.max_rpm ? `До ${data.limits.max_rpm} запросов в минуту на ключ` : "Частота запросов не ограничена"} · самостоятельно можно выпустить {data.limits.max_keys} {plural(data.limits.max_keys, "ключ", "ключа", "ключей")}
            </div>
          </div>
          <Link to="/cabinet/claims" className="inline-flex items-center gap-1 text-13 font-medium text-brand hover:underline">
            Подать заявку <ArrowRight className="size-3.5" />
          </Link>
        </Card>
      </Section>
    </>
  );
}

const warnStyle: Record<Warning["level"], { box: string; icon: typeof Info }> = {
  info: { box: "bg-brand-tint text-foreground [&_svg]:text-brand", icon: Info },
  warn: { box: "bg-waiting/10 text-foreground [&_svg]:text-waiting", icon: AlertTriangle },
  danger: { box: "bg-block/10 text-foreground [&_svg]:text-block", icon: CircleAlert },
};

function Warnings({ list }: { list: Warning[] }) {
  return (
    <div className="stagger space-y-2">
      {list.map((w, i) => {
        const st = warnStyle[w.level];
        const body = (
          <>
            <st.icon className="mt-0.5 size-4 shrink-0" />
            <span className="min-w-0 flex-1">{w.text}</span>
            {w.link && <ArrowRight className="mt-0.5 size-4 shrink-0 !text-muted-foreground transition-transform group-hover:translate-x-0.5" />}
          </>
        );
        const cls = cn("group flex items-start gap-2.5 rounded-lg px-3 py-2.5 text-13", st.box);
        return w.link ? (
          <Link key={i} to={w.link} className={cn(cls, "transition-opacity hover:opacity-80")}>
            {body}
          </Link>
        ) : (
          <div key={i} className={cls}>
            {body}
          </div>
        );
      })}
    </div>
  );
}

function BudgetCard({ b }: { b: OwnBudget }) {
  const tone = budgetTone(b.percent);
  return (
    <Card className="lift flex items-center gap-4 p-4">
      <div className="relative">
        <Ring percent={b.percent} tone={tone} />
        <span className="absolute inset-0 flex items-center justify-center text-13 font-medium tabular-nums">{Math.round(b.percent)}%</span>
      </div>
      <div className="min-w-0 flex-1">
        <div className="truncate text-13 text-muted-foreground">
          {b.title} · {b.period === "day" ? "на день" : "на месяц"}
        </div>
        <div className="mt-0.5 text-18 font-medium tabular-nums">Осталось {rub(b.left)}</div>
        <div className="text-12 text-muted-foreground">
          израсходовано {rub(b.spent)} из {rub(b.limit)}
        </div>
      </div>
    </Card>
  );
}

function Share({ label, value, total, tone, to, format = num, extra }: { label: React.ReactNode; value: number; total: number; tone: string; to?: string; format?: (v: number) => string; extra?: string }) {
  const p = total > 0 ? (value / total) * 100 : 0;
  const body = (
    <>
      <div className="flex items-baseline gap-2">
        <span className="min-w-0 flex-1 truncate text-13">{label}</span>
        {extra && <span className="text-12 text-muted-foreground">{extra}</span>}
        <span className="text-13 font-medium tabular-nums">{format(value)}</span>
        <span className="w-9 text-right text-12 tabular-nums text-muted-foreground">{p > 0 && p < 1 ? "<1" : Math.round(p)}%</span>
      </div>
      <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-accent">
        <div className="h-full rounded-full transition-[width] duration-700 ease-out" style={{ width: `${p}%`, background: tone }} />
      </div>
    </>
  );
  return to ? (
    <Link to={to} className="block px-4 py-3 transition-colors hover:bg-accent/50">
      {body}
    </Link>
  ) : (
    <div className="px-4 py-3">{body}</div>
  );
}

const order: Decision[] = ["external", "mask", "local", "block"];

// DayChart — расход по дням; при наведении показывает день подробно.
// fillDays дополняет ряд днями без запросов: график и календарь показывают весь период.
function fillDays(days: Day[], n: number): Day[] {
  const by = new Map(days.map((d) => [d.date, d]));
  const out: Day[] = [];
  for (let i = n - 1; i >= 0; i--) {
    const date = new Date(Date.now() - i * 864e5).toISOString().slice(0, 10);
    out.push(by.get(date) ?? { date, requests: 0, tokens_in: 0, tokens_out: 0, cost: 0, external: 0, mask: 0, local: 0, block: 0 });
  }
  return out;
}

function DayChart({ days }: { days: Day[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const max = Math.max(...days.map((d) => d.cost), 0);
  const maxReq = Math.max(...days.map((d) => d.requests), 0);
  if (maxReq === 0) return <div className="py-10 text-center text-13 text-muted-foreground">За период запросов не было. Выпустите ключ и подключите инструмент — расход появится здесь.</div>;
  const h = 160;
  const active = hover === null ? null : days[hover];
  return (
    <div>
      <div className="mb-3 flex min-h-10 flex-wrap items-end gap-x-5 gap-y-1 text-12">
        {active ? (
          <>
            <div>
              <div className="text-muted-foreground">{fmtDay(active.date)}</div>
              <div className="text-14 font-medium tabular-nums">{rub(active.cost)}</div>
            </div>
            <div className="text-muted-foreground">
              {num(active.requests)} {plural(active.requests, "запрос", "запроса", "запросов")}
            </div>
            {order
              .filter((d) => active[d] > 0)
              .map((d) => (
                <span key={d} className="inline-flex items-center gap-1.5 text-muted-foreground">
                  <span className="size-2 rounded-full" style={{ background: `var(--${d})` }} />
                  {decisionLabel[d].toLowerCase()}: {active[d]}
                </span>
              ))}
          </>
        ) : (
          order.map((d) => (
            <span key={d} className="inline-flex items-center gap-1.5 text-muted-foreground">
              <span className="size-2 rounded-full" style={{ background: `var(--${d})` }} />
              {decisionLabel[d]}
            </span>
          ))
        )}
      </div>
      <div className="flex items-end gap-[3px]" style={{ height: h }} onMouseLeave={() => setHover(null)}>
        {days.map((d, i) => {
          // Высота столбца — расход; если расхода нет (локальные модели), запросы всё равно видны.
          const height = max > 0 && d.cost > 0 ? Math.max(4, (d.cost / max) * h) : d.requests > 0 ? 4 : 1;
          return (
            <button
              key={d.date}
              type="button"
              aria-label={`${fmtDay(d.date)}: ${rub(d.cost)}, ${d.requests} ${plural(d.requests, "запрос", "запроса", "запросов")}`}
              onMouseEnter={() => setHover(i)}
              onFocus={() => setHover(i)}
              onBlur={() => setHover(null)}
              className="group flex h-full min-w-0 flex-1 cursor-default items-end outline-none"
            >
              <span className={cn("grow flex w-full flex-col-reverse overflow-hidden rounded-[3px] transition-opacity", hover !== null && hover !== i && "opacity-40", d.requests === 0 && "bg-accent")} style={{ height, animationDelay: `${Math.min(i * 8, 400)}ms` }}>
                {d.requests > 0 && order.map((k) => d[k] > 0 && <span key={k} style={{ flexGrow: d[k], background: `var(--${k})` }} />)}
              </span>
            </button>
          );
        })}
      </div>
      <div className="mt-2 flex justify-between text-11 text-muted-foreground">
        <span>{fmtDay(days[0].date)}</span>
        <span>{fmtDay(days[days.length - 1].date)}</span>
      </div>
    </div>
  );
}

const weekdays = ["пн", "ср", "пт"];

// Calendar — календарь активности: недели по столбцам, дни недели по строкам.
function Calendar({ days }: { days: Day[] }) {
  const max = Math.max(...days.map((d) => d.requests), 1);
  // Сдвиг первого дня до понедельника.
  const first = (new Date(days[0].date + "T00:00:00Z").getUTCDay() + 6) % 7;
  const cells: (Day | null)[] = [...Array(first).fill(null), ...days];
  const weeks = Math.ceil(cells.length / 7);
  const level = (n: number) => (n === 0 ? 0 : Math.min(4, Math.ceil((n / max) * 4)));
  const shade = ["var(--accent)", "color-mix(in srgb, var(--brand) 25%, transparent)", "color-mix(in srgb, var(--brand) 50%, transparent)", "color-mix(in srgb, var(--brand) 75%, transparent)", "var(--brand)"];
  return (
    <div className="flex gap-2">
      <div className="grid grid-rows-7 gap-[3px] text-11 text-muted-foreground" style={{ gridAutoRows: "1fr" }}>
        {[0, 1, 2, 3, 4, 5, 6].map((r) => (
          <span key={r} className="flex h-full items-center leading-none">
            {r % 2 === 0 ? weekdays[r / 2] : ""}
          </span>
        ))}
      </div>
      <div className="grid min-w-0 flex-1 grid-flow-col grid-rows-7 gap-[3px]" style={{ gridTemplateColumns: `repeat(${weeks}, minmax(0, 1fr))` }}>
        {cells.map((d, i) =>
          d ? (
            <Tip key={d.date} text={`${fmtDay(d.date)}: ${d.requests} ${plural(d.requests, "запрос", "запроса", "запросов")}, ${rub(d.cost)}`}>
              <span tabIndex={0} className="aspect-square max-h-6 w-full rounded-[3px] outline-none transition-transform hover:scale-110 focus-visible:ring-2 focus-visible:ring-ring/60" style={{ background: shade[level(d.requests)] }} />
            </Tip>
          ) : (
            <span key={`e${i}`} />
          ),
        )}
      </div>
    </div>
  );
}
