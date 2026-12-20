import { Activity, Coins, Hash, RefreshCw, ShieldCheck } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button, Card, Empty, ErrorNote, Loading, Page, Section, Tabs } from "../components/ui";
import { api, type Day, type Decision, type Group, type Stats } from "../lib/api";
import { classes, classLabel, decisionLabel, decisions } from "../lib/labels";
import { useData } from "../lib/useData";
import { cn, fmtDay, num, percent, plural, rub, short } from "../lib/utils";

const periods = [
  { value: "7", label: "7 дней" },
  { value: "30", label: "30 дней" },
  { value: "90", label: "90 дней" },
];

const color: Record<Decision, string> = { external: "var(--external)", mask: "var(--mask)", local: "var(--local)", block: "var(--block)" };

export function Overview() {
  const [days, setDays] = useState("30");
  const { data, error, loading, reload } = useData(() => api.stats(Number(days)), [days]);

  return (
    <Page
      wide
      title="Обзор"
      description="Сколько запросов прошло через шлюз, какие решения он принял и во что обошлись модели."
      actions={
        <>
          <Tabs value={days} onChange={setDays} items={periods} />
          <Button variant="outline" size="icon" aria-label="Обновить" onClick={reload}>
            <RefreshCw className={cn(loading && "animate-spin")} />
          </Button>
        </>
      }
    >
      <ErrorNote>{error}</ErrorNote>
      {!data ? !error && <Loading /> : <Content stats={data} />}
    </Page>
  );
}

function Content({ stats }: { stats: Stats }) {
  const total = stats.total.requests;
  const kept = (stats.decisions.local ?? 0) + (stats.decisions.block ?? 0) + (stats.decisions.mask ?? 0);
  return (
    <>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Kpi icon={<Activity />} label="Запросы" value={short(total)} hint={`${num(total)} ${plural(total, "запрос", "запроса", "запросов")} за период`} />
        <Kpi icon={<ShieldCheck />} label="Защищено" value={percent(kept, total)} hint={`${num(kept)} не ушло наружу в исходном виде`} tone="var(--local)" />
        <Kpi icon={<Coins />} label="Расходы" value={rub(stats.total.cost)} hint="на внешние модели" />
        <Kpi icon={<Hash />} label="Токены" value={short(stats.total.tokens_in + stats.total.tokens_out)} hint={`${short(stats.total.tokens_in)} на входе, ${short(stats.total.tokens_out)} на выходе`} />
      </div>

      {total === 0 ? (
        <Card>
          <Empty icon={<Activity />} title="Запросов пока нет" hint="Выпустите ключ в разделе «Ключи» и направьте инструмент на адрес шлюза — здесь появится статистика." />
        </Card>
      ) : (
        <>
          <div className="grid gap-3 lg:grid-cols-3">
            <Card className="p-4 lg:col-span-2">
              <div className="mb-4 flex flex-wrap items-center gap-x-4 gap-y-2">
                <h2 className="mr-auto text-14 font-medium">Решения по дням</h2>
                {decisions.map((d) => (
                  <span key={d} className="flex items-center gap-1.5 text-12 text-muted-foreground">
                    <span className="size-2 rounded-sm" style={{ background: color[d] }} />
                    {decisionLabel[d]}
                  </span>
                ))}
              </div>
              <DaysChart days={stats.days} />
            </Card>
            <Card className="p-4">
              <h2 className="mb-4 text-14 font-medium">Что нашла проверка</h2>
              <Classes stats={stats} />
            </Card>
          </div>
          <Breakdown stats={stats} />
        </>
      )}
    </>
  );
}

function Kpi({ icon, label, value, hint, tone }: { icon: ReactNode; label: string; value: string; hint: string; tone?: string }) {
  return (
    <Card className="min-w-0 p-4">
      <div className="flex items-center gap-1.5 text-12 text-muted-foreground [&_svg]:size-3.5">
        {icon}
        {label}
      </div>
      <div className="mt-2 truncate text-24 font-medium tabular-nums" style={tone ? { color: tone } : undefined}>
        {value}
      </div>
      <div className="mt-0.5 text-12 text-muted-foreground">{hint}</div>
    </Card>
  );
}

function DaysChart({ days }: { days: Day[] }) {
  const [active, setActive] = useState<number | null>(null);
  const max = Math.max(1, ...days.map((d) => d.requests));
  const shown = active !== null ? days[active] : null;
  const step = Math.ceil(days.length / 6);
  return (
    <div>
      <div className="flex h-5 items-center gap-3 text-12 text-muted-foreground">
        {shown ? (
          <>
            <span className="font-medium text-foreground">{fmtDay(shown.date)}</span>
            <span>
              {num(shown.requests)} {plural(shown.requests, "запрос", "запроса", "запросов")}
            </span>
            <span className="hidden sm:inline">{rub(shown.cost)}</span>
          </>
        ) : (
          <span>Наведите на столбец, чтобы увидеть день</span>
        )}
      </div>
      <div className="mt-2 flex h-44 items-end gap-px sm:gap-0.5" onMouseLeave={() => setActive(null)}>
        {days.map((d, i) => (
          <button
            key={d.date}
            type="button"
            aria-label={`${fmtDay(d.date)}: ${d.requests}`}
            onMouseEnter={() => setActive(i)}
            onFocus={() => setActive(i)}
            onClick={() => setActive(i)}
            className={cn("group flex h-full min-w-0 flex-1 flex-col justify-end rounded-sm outline-none", active === i && "bg-accent")}
          >
            <div className="flex w-full flex-col-reverse overflow-hidden rounded-[3px]" style={{ height: `${(d.requests / max) * 100}%`, minHeight: d.requests ? 3 : 0 }}>
              {decisions.map((k) => (d[k] ? <div key={k} style={{ flexGrow: d[k], background: color[k] }} /> : null))}
            </div>
            {!d.requests && <div className="h-px w-full bg-border" />}
          </button>
        ))}
      </div>
      <div className="mt-1.5 flex gap-px text-11 text-muted-foreground sm:gap-0.5">
        {days.map((d, i) => (
          <span key={d.date} className="min-w-0 flex-1 overflow-visible whitespace-nowrap">
            {i % step === 0 ? fmtDay(d.date) : ""}
          </span>
        ))}
      </div>
    </div>
  );
}

function Classes({ stats }: { stats: Stats }) {
  const total = stats.total.requests;
  const found = classes.filter((c) => stats.classes[c]);
  if (!found.length) return <p className="text-13 text-muted-foreground">За период чувствительных данных в запросах не найдено.</p>;
  return (
    <div className="space-y-3.5">
      {classes.map((c) => {
        const n = stats.classes[c] ?? 0;
        return (
          <div key={c}>
            <div className="mb-1.5 flex items-baseline gap-2 text-13">
              <span className="min-w-0 flex-1 truncate">{classLabel[c]}</span>
              <span className="tabular-nums text-muted-foreground">
                {num(n)} · {percent(n, total)}
              </span>
            </div>
            <div className="h-1.5 overflow-hidden rounded-full bg-accent">
              <div className="h-full rounded-full bg-waiting" style={{ width: `${total ? (n / total) * 100 : 0}%` }} />
            </div>
          </div>
        );
      })}
      <p className="pt-1 text-12 text-muted-foreground">Доля запросов, в которых встретился класс данных.</p>
    </div>
  );
}

type Dim = "models" | "keys" | "owners" | "teams" | "projects";
const dims: { value: Dim; label: string }[] = [
  { value: "models", label: "Модели" },
  { value: "keys", label: "Ключи" },
  { value: "owners", label: "Владельцы" },
  { value: "teams", label: "Команды" },
  { value: "projects", label: "Проекты" },
];

function Breakdown({ stats }: { stats: Stats }) {
  const [dim, setDim] = useState<Dim>("models");
  const rows: Group[] = stats[dim];
  const maxCost = Math.max(...rows.map((r) => r.cost), 0);
  const maxReq = Math.max(...rows.map((r) => r.requests), 1);
  return (
    <Section title="Потребление" actions={<Tabs value={dim} onChange={setDim} items={dims} className="max-w-full flex-wrap" />}>
      <Card className="overflow-hidden">
        {rows.length === 0 ? (
          <Empty icon={<Hash />} title="Нет данных" hint="У ключей не заполнено это поле, поэтому разрез пуст." />
        ) : (
          <div className="divide-y divide-border">
            <div className="hidden grid-cols-[minmax(0,1fr)_90px_120px_110px] gap-4 px-4 py-2 text-12 text-muted-foreground sm:grid">
              <span>Название</span>
              <span className="text-right">Запросы</span>
              <span className="text-right">Токены</span>
              <span className="text-right">Расходы</span>
            </div>
            {rows.map((r) => (
              <div key={r.name} className="relative px-4 py-2.5">
                <div className="absolute inset-y-0 left-0 bg-brand-tint" style={{ width: `${maxCost > 0 ? (r.cost / maxCost) * 100 : (r.requests / maxReq) * 100}%` }} />
                <div className="relative grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-0.5 sm:grid-cols-[minmax(0,1fr)_90px_120px_110px]">
                  <span className="truncate text-13 font-medium">{r.name}</span>
                  <span className="text-right text-13 tabular-nums sm:order-last">{rub(r.cost)}</span>
                  <span className="text-12 tabular-nums text-muted-foreground sm:text-right sm:text-13 sm:text-foreground">
                    {num(r.requests)}
                    <span className="sm:hidden"> {plural(r.requests, "запрос", "запроса", "запросов")}</span>
                  </span>
                  <span className="text-right text-12 tabular-nums text-muted-foreground sm:text-13">{short(r.tokens_in + r.tokens_out)}<span className="sm:hidden"> токенов</span></span>
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>
    </Section>
  );
}
