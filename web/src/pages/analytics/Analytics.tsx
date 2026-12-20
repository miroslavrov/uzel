import { Activity, AlertTriangle, Coins, Download, Gauge, RefreshCw, ShieldCheck, Timer } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { ChartCard, ChartEmpty } from "../../components/charts/Card";
import { BarList, Donut, HourHeatmap, YearCalendar } from "../../components/charts/Parts";
import { groupLabel, groupRows, metricRows, TimeChart } from "../../components/charts/TimeChart";
import { classColor, colorAt, decisionColor, fmt, otherColor } from "../../components/charts/theme";
import { Button, ErrorNote, Page, Tabs } from "../../components/ui";
import type { DataClass, Decision } from "../../lib/api";
import { classes, classLabel, decisionLabel, decisions } from "../../lib/labels";
import { useSession } from "../../lib/session";
import { cn } from "../../lib/utils";
import { analyticsApi, type Filter, type GroupBy, type GroupRow, type Metrics, type Series, type SeriesQuery } from "./api";
import { DAY, range, stepFor, usePeriod, type Period } from "./period";
import { groupOptions, Kpi, useFacets, useJournalLink, useParam, useSeries } from "./shared";
import { Hint, Menu, PeriodPicker, QueryBoundary, Select, Skeleton, Switch } from "./ui";

const tabs = [
  { value: "spend", label: "Расходы" },
  { value: "usage", label: "Использование" },
  { value: "latency", label: "Задержки" },
  { value: "security", label: "Безопасность" },
  { value: "reliability", label: "Надёжность" },
];

// Разрез графика в журнале — это поле отбора.
const groupFilter: Record<string, keyof Filter> = { model: "model", provider: "provider", team: "team", project: "project", key: "key_id", decision: "decision", zone: "zone" };

interface Ctx {
  period: Period;
  base: SeriesQuery;
  compare: boolean;
  // total — общий ряд без разреза, общий для всех вкладок.
  total?: Series;
  loading: boolean;
  open: ReturnType<typeof useJournalLink>;
}

export function Analytics() {
  return (
    <QueryBoundary>
      <AnalyticsPage />
    </QueryBoundary>
  );
}

function AnalyticsPage() {
  const { period, setPeriod } = usePeriod("30d");
  const [tab, setTab] = useParam("tab", "spend");
  const [team, setTeam] = useParam("team");
  const [project, setProject] = useParam("project");
  const [model, setModel] = useParam("model");
  const [keyId, setKeyId] = useParam("key_id");
  const [cmp, setCmp] = useParam("compare", "1");
  const compare = cmp === "1";
  const facets = useFacets();
  const { user } = useSession();
  const qc = useQueryClient();

  const filter: Filter = useMemo(() => ({ ...range(period), team, project, model, key_id: keyId }), [period, team, project, model, keyId]);
  const step = stepFor(period);
  const base: SeriesQuery = useMemo(() => ({ ...filter, step }), [filter, step]);
  const total = useSeries({ ...base, compare });
  const open = useJournalLink(filter);
  const ctx: Ctx = { period, base, compare, total: total.data, loading: total.isLoading, open };

  return (
    <Page
      wide
      title="Аналитика"
      description="Расходы, использование, задержки, безопасность и надёжность за выбранный период. Нажатие на точку графика открывает журнал с тем же отбором."
      actions={
        <>
          <PeriodPicker period={period} onChange={setPeriod} />
          <Menu
            trigger={
              <Button variant="outline" size="icon" aria-label="Выгрузить">
                <Download />
              </Button>
            }
            items={[
              { label: "Ряд по времени, CSV", icon: <Download />, onSelect: () => analyticsApi.seriesCSV(base) },
              { label: "По моделям, CSV", icon: <Download />, onSelect: () => analyticsApi.seriesCSV({ ...filter, group: "model", top: 100 }) },
              { label: "По командам, CSV", icon: <Download />, onSelect: () => analyticsApi.seriesCSV({ ...filter, group: "team", top: 100 }) },
              { label: "По ключам, CSV", icon: <Download />, onSelect: () => analyticsApi.seriesCSV({ ...filter, group: "key", top: 100 }) },
            ]}
          />
          <Button variant="outline" size="icon" aria-label="Обновить" onClick={() => qc.invalidateQueries({ queryKey: ["series"] })}>
            <RefreshCw className={cn(total.isFetching && "animate-spin")} />
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          {user.role !== "lead" && <Select label="Команда" all="Все команды" value={team} onChange={setTeam} options={(facets?.teams ?? []).map((v) => ({ value: v, label: v }))} />}
          <Select label="Проект" all="Все проекты" value={project} onChange={setProject} options={(facets?.projects ?? []).map((v) => ({ value: v, label: v }))} />
          <Select label="Модель" all="Все модели" value={model} onChange={setModel} options={(facets?.models ?? []).map((v) => ({ value: v, label: v }))} />
          <Select label="Ключ" all="Все ключи" value={keyId} onChange={setKeyId} options={(facets?.keys ?? []).map((k) => ({ value: k.value, label: k.label || k.value }))} />
          <label className="ml-auto flex items-center gap-2 text-13 text-muted-foreground">
            <Switch checked={compare} onChange={(v) => setCmp(v ? "1" : "0")} label="Сравнение с прошлым периодом" />
            Сравнить с прошлым периодом
          </label>
        </div>
        <Tabs value={tab} onChange={setTab} items={tabs} className="border-b border-border pb-2" />
        <ErrorNote>{total.error instanceof Error ? total.error.message : ""}</ErrorNote>
        <div key={tab} className="space-y-3">
          {tab === "spend" && <Spend {...ctx} />}
          {tab === "usage" && <Usage {...ctx} />}
          {tab === "latency" && <Latency {...ctx} />}
          {tab === "security" && <Security {...ctx} />}
          {tab === "reliability" && <Reliability {...ctx} />}
        </div>
      </div>
    </Page>
  );
}

const grid4 = "grid grid-cols-2 gap-3 lg:grid-cols-4";
const grid2 = "grid gap-3 lg:grid-cols-2";

function prevRows(c: Ctx, pick: Record<string, (m: Metrics) => number>) {
  return c.compare && c.total?.previous ? metricRows(c.total.previous, pick) : undefined;
}

function spark(s: Series | undefined, pick: (m: Metrics) => number) {
  return metricRows(s, { v: pick }).map((r) => Number(r.v));
}

function GroupSelect({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const facets = useFacets();
  const tags = (facets?.tag_keys ?? []).map((k) => ({ value: `tag:${k}`, label: `По метке «${k}»` }));
  return <Select label="Разрез" value={value} onChange={onChange} options={[...groupOptions, ...tags]} className="h-7" />;
}

// useGrouped — ряд с разрезом; отбор по метке считается по журналу, остальное по свёртке.
function useGrouped(c: Ctx, group: string, order: SeriesQuery["order"], top = 6, withStep = true) {
  return useSeries({ ...c.base, step: withStep ? c.base.step : undefined, group: group as GroupBy, order, top });
}

function pickGroup(c: Ctx, group: string, key?: string, t?: string) {
  const field = groupFilter[group];
  const extra: Filter = {};
  if (key && key !== "__other__") {
    if (field) Object.assign(extra, { [field]: key });
    else if (group.startsWith("tag:")) extra.tag = `${group.slice(4)}=${key}`;
  }
  c.open(extra, t ? { t, step: c.base.step ?? "" } : undefined);
}

function Spend(c: Ctx) {
  const [group, setGroup] = useParam("by", "model");
  const grouped = useGrouped(c, group, "cost");
  const keys = useGrouped(c, "key", "cost", 8, false);
  const year = useSeries({ ...c.base, from: new Date(c.period.to.getTime() - 371 * DAY).toISOString(), step: "day" });
  const t = c.total?.total;
  const p = c.compare ? c.total?.previous?.total : undefined;
  const { rows, lines } = groupRows(grouped.data, (m) => m.cost);
  const per = (m?: Metrics) => (m && m.requests ? m.cost / m.requests : 0);
  const per1k = (m?: Metrics) => (m && m.tokens_in + m.tokens_out ? (m.cost / (m.tokens_in + m.tokens_out)) * 1000 : 0);
  const days = Math.max((c.period.to.getTime() - c.period.from.getTime()) / DAY, 1);
  return (
    <>
      <div className={grid4}>
        <Kpi index={0} icon={<Coins />} label="Расходы" value={fmt.rub(t?.cost ?? 0)} now={t?.cost} before={p?.cost} good="down" hint="на внешние модели" spark={spark(c.total, (m) => m.cost)} loading={c.loading} />
        <Kpi index={1} label="В среднем за день" value={fmt.rub((t?.cost ?? 0) / days)} hint={`за ${Math.round(days)} дн.`} loading={c.loading} />
        <Kpi index={2} label="Стоимость запроса" value={fmt.rub(per(t))} now={per(t)} before={p && per(p)} good="down" hint="в среднем" spark={spark(c.total, per)} color="var(--mask)" loading={c.loading} />
        <Kpi index={3} label="За 1000 токенов" value={fmt.rub(per1k(t))} now={per1k(t)} before={p && per1k(p)} good="down" hint="вход и выход вместе" spark={spark(c.total, per1k)} color="var(--waiting)" loading={c.loading} />
      </div>
      <ChartCard index={4} title="Расходы по времени" hint="Пунктир — тот же отрезок прошлого периода">
        <TimeChart rows={metricRows(c.total, { cost: (m) => m.cost })} previous={prevRows(c, { cost: (m) => m.cost })} lines={[{ key: "cost", label: "Расходы", color: "var(--external)" }]} step={c.base.step!} format={fmt.rub} axisFormat={fmt.rubAxis} onPick={(t) => c.open({}, { t, step: c.base.step! })} />
      </ChartCard>
      <ChartCard index={5} title="Из чего складываются расходы" hint="Столбцы с накоплением: первые шесть значений разреза и прочие" actions={<GroupSelect value={group} onChange={setGroup} />}>
        {grouped.isLoading ? <Skeleton className="h-[270px]" /> : <TimeChart kind="bar" stacked rows={rows} lines={lines} step={c.base.step!} format={fmt.rub} axisFormat={fmt.rubAxis} onPick={(t, key) => pickGroup(c, group, key, t)} />}
      </ChartCard>
      <div className={grid2}>
        <ChartCard index={6} title="Доли расходов" hint="Нажмите на долю, чтобы открыть её запросы">
          <Donut centerLabel="всего" format={fmt.rub} slices={slices(grouped.data, (m) => m.cost)} onPick={(k) => pickGroup(c, group, k)} />
        </ChartCard>
        <ChartCard index={7} title="Самые дорогие ключи">
          <BarList format={fmt.rub} rows={bars(keys.data, (m) => m.cost, (g) => `${fmt.short(g.requests)} запр.`)} onPick={(k) => c.open({ key_id: k })} />
        </ChartCard>
      </div>
      <ChartCard index={8} title="Расходы по дням за год" hint="Чем насыщеннее клетка, тем больше потрачено. Нажатие открывает журнал за этот день.">
        {year.data ? <YearCalendar points={year.data.points} to={year.data.to} pick={(m) => m.cost} format={fmt.rub} unit="Расходы" color="var(--external)" onPick={(day) => c.open({ from: `${day}T00:00:00Z`, to: new Date(Date.parse(`${day}T00:00:00Z`) + DAY).toISOString() })} /> : <Skeleton className="h-[150px]" />}
      </ChartCard>
    </>
  );
}

function slices(s: Series | undefined, pick: (m: Metrics) => number) {
  return (s?.groups ?? []).map((g, i) => ({ key: g.key, label: groupLabel(g.key, g.label), value: pick(g), color: g.key === "__other__" ? otherColor : colorAt(i) }));
}

function bars(s: Series | undefined, pick: (m: Metrics) => number, hint?: (g: GroupRow) => string) {
  return (s?.groups ?? []).map((g) => ({ key: g.key, label: groupLabel(g.key, g.label), value: pick(g), hint: hint?.(g) }));
}

// Почасовой ряд для тепловой карты: не длиннее 60 дней.
function useHourly(c: Ctx, extra: Filter = {}) {
  const from = new Date(Math.max(c.period.from.getTime(), c.period.to.getTime() - 60 * DAY));
  const clipped = from.getTime() !== c.period.from.getTime();
  return { ...useSeries({ ...c.base, ...extra, from: from.toISOString(), step: "hour" }), clipped };
}

function Usage(c: Ctx) {
  const [group, setGroup] = useParam("by", "model");
  const grouped = useGrouped(c, group, "requests");
  const teams = useGrouped(c, "team", "requests", 8, false);
  const hourly = useHourly(c);
  const year = useSeries({ ...c.base, from: new Date(c.period.to.getTime() - 371 * DAY).toISOString(), step: "day" });
  const t = c.total?.total;
  const p = c.compare ? c.total?.previous?.total : undefined;
  const { rows, lines } = groupRows(grouped.data, (m) => m.requests);
  const tokens = (m?: Metrics) => (m ? m.tokens_in + m.tokens_out : 0);
  return (
    <>
      <div className={grid4}>
        <Kpi index={0} icon={<Activity />} label="Запросы" value={fmt.short(t?.requests ?? 0)} now={t?.requests} before={p?.requests} hint={`${fmt.count(t?.requests ?? 0)} за период`} spark={spark(c.total, (m) => m.requests)} loading={c.loading} onClick={() => c.open()} />
        <Kpi index={1} label="Токены на входе" value={fmt.short(t?.tokens_in ?? 0)} now={t?.tokens_in} before={p?.tokens_in} spark={spark(c.total, (m) => m.tokens_in)} color="var(--mask)" loading={c.loading} />
        <Kpi index={2} label="Токены на выходе" value={fmt.short(t?.tokens_out ?? 0)} now={t?.tokens_out} before={p?.tokens_out} spark={spark(c.total, (m) => m.tokens_out)} color="var(--local)" loading={c.loading} />
        <Kpi index={3} label="Токенов на запрос" value={fmt.short(t?.requests ? tokens(t) / t.requests : 0)} hint={`потоковых ответов: ${fmt.pct(t?.requests ? t.streams / t.requests : 0)}`} loading={c.loading} />
      </div>
      <ChartCard index={4} title="Запросы по времени" hint="Пунктир — прошлый период">
        <TimeChart rows={metricRows(c.total, { requests: (m) => m.requests })} previous={prevRows(c, { requests: (m) => m.requests })} lines={[{ key: "requests", label: "Запросы", color: "var(--external)" }]} step={c.base.step!} format={fmt.count} axisFormat={fmt.short} onPick={(t) => c.open({}, { t, step: c.base.step! })} />
      </ChartCard>
      <div className={grid2}>
        <ChartCard index={5} title="Запросы по разрезу" actions={<GroupSelect value={group} onChange={setGroup} />}>
          {grouped.isLoading ? <Skeleton className="h-[270px]" /> : <TimeChart kind="bar" stacked rows={rows} lines={lines} step={c.base.step!} format={fmt.count} axisFormat={fmt.short} onPick={(t, key) => pickGroup(c, group, key, t)} />}
        </ChartCard>
        <ChartCard index={6} title="Токены" hint="На входе и на выходе">
          <TimeChart
            kind="area"
            stacked
            rows={metricRows(c.total, { in: (m) => m.tokens_in, out: (m) => m.tokens_out })}
            lines={[
              { key: "in", label: "На входе", color: "var(--mask)" },
              { key: "out", label: "На выходе", color: "var(--local)" },
            ]}
            step={c.base.step!}
            format={fmt.count}
            axisFormat={fmt.short}
          />
        </ChartCard>
      </div>
      <div className={grid2}>
        <ChartCard index={7} title="Когда работают с моделями" hint={`День недели × час, местное время${hourly.clipped ? "; последние 60 дней периода" : ""}`}>
          {hourly.data ? <HourHeatmap points={hourly.data.points} pick={(m) => m.requests} format={fmt.count} unit="Запросы" /> : <Skeleton className="h-[220px]" />}
        </ChartCard>
        <ChartCard index={8} title="Команды по числу запросов">
          <BarList format={fmt.count} rows={bars(teams.data, (m) => m.requests, (g) => fmt.rub(g.cost))} onPick={(k) => c.open({ team: k })} color="var(--local)" />
        </ChartCard>
      </div>
      <ChartCard index={9} title="Активность по дням за год" hint="Число запросов в день. Нажатие открывает журнал за этот день.">
        {year.data ? <YearCalendar points={year.data.points} to={year.data.to} pick={(m) => m.requests} format={fmt.count} unit="Запросы" onPick={(day) => c.open({ from: `${day}T00:00:00Z`, to: new Date(Date.parse(`${day}T00:00:00Z`) + DAY).toISOString() })} /> : <Skeleton className="h-[150px]" />}
      </ChartCard>
    </>
  );
}

function Latency(c: Ctx) {
  const models = useGrouped(c, "model", "requests", 20, false);
  const t = c.total?.total;
  const p = c.compare ? c.total?.previous?.total : undefined;
  return (
    <>
      <div className={grid4}>
        <Kpi index={0} icon={<Timer />} label="Задержка p50" value={fmt.ms(t?.p50 ?? 0)} now={t?.p50} before={p?.p50} good="down" hint="половина запросов быстрее" spark={spark(c.total, (m) => m.p50)} loading={c.loading} />
        <Kpi index={1} label="Задержка p95" value={fmt.ms(t?.p95 ?? 0)} now={t?.p95} before={p?.p95} good="down" hint={`p99 — ${fmt.ms(t?.p99 ?? 0)}`} spark={spark(c.total, (m) => m.p95)} color="var(--waiting)" loading={c.loading} />
        <Kpi index={2} label="До первого байта" value={fmt.ms(t?.ttfb_p50 ?? 0)} now={t?.ttfb_p50} before={p?.ttfb_p50} good="down" hint={`потоковые ответы, p95 — ${fmt.ms(t?.ttfb_p95 ?? 0)}`} spark={spark(c.total, (m) => m.ttfb_p50)} color="var(--mask)" loading={c.loading} />
        <Kpi index={3} icon={<Gauge />} label="Добавлено шлюзом" value={fmt.ms(t?.overhead_p50 ?? 0)} now={t?.overhead_p50} before={p?.overhead_p50} good="down" hint={`проверка и маскирование, p95 — ${fmt.ms(t?.overhead_p95 ?? 0)}`} spark={spark(c.total, (m) => m.overhead_p50)} color="var(--local)" loading={c.loading} />
      </div>
      <ChartCard index={4} title="Задержка ответа" hint="Процентили времени полного ответа по запросам, дошедшим до модели">
        <TimeChart
          kind="line"
          rows={metricRows(c.total, { p50: (m) => m.p50, p95: (m) => m.p95, p99: (m) => m.p99 })}
          previous={prevRows(c, { p50: (m) => m.p50 })}
          lines={[
            { key: "p50", label: "p50", color: "var(--external)" },
            { key: "p95", label: "p95", color: "var(--waiting)" },
            { key: "p99", label: "p99", color: "var(--block)" },
          ]}
          step={c.base.step!}
          format={fmt.ms}
          onPick={(t) => c.open({}, { t, step: c.base.step! })}
        />
      </ChartCard>
      <div className={grid2}>
        <ChartCard index={5} title="Время до первого байта" hint="Потоковые ответы: от приёма запроса до первой части ответа клиенту">
          <TimeChart
            kind="line"
            rows={metricRows(c.total, { p50: (m) => m.ttfb_p50, p95: (m) => m.ttfb_p95 })}
            lines={[
              { key: "p50", label: "p50", color: "var(--mask)" },
              { key: "p95", label: "p95", color: "var(--waiting)" },
            ]}
            step={c.base.step!}
            format={fmt.ms}
            height={200}
          />
        </ChartCard>
        <ChartCard index={6} title="Задержка, добавленная шлюзом" hint="Всё время запроса за вычетом ожидания модели">
          <TimeChart
            kind="area"
            rows={metricRows(c.total, { p50: (m) => m.overhead_p50, p95: (m) => m.overhead_p95 })}
            lines={[
              { key: "p95", label: "p95", color: "var(--waiting)" },
              { key: "p50", label: "p50", color: "var(--local)" },
            ]}
            step={c.base.step!}
            format={fmt.ms}
            height={200}
          />
        </ChartCard>
      </div>
      <ChartCard index={7} title="Задержка по моделям" flush>
        <Table
          loading={models.isLoading}
          rows={models.data?.groups.filter((g) => g.key !== "__other__") ?? []}
          onPick={(g) => c.open({ model: g.key })}
          columns={[
            { label: "Запросы", value: (g) => fmt.count(g.requests) },
            { label: "p50", value: (g) => fmt.ms(g.p50) },
            { label: "p95", value: (g) => fmt.ms(g.p95), bar: (g) => g.p95, color: "var(--waiting)" },
            { label: "p99", value: (g) => fmt.ms(g.p99) },
            { label: "Первый байт p50", value: (g) => (g.streams ? fmt.ms(g.ttfb_p50) : "—") },
            { label: "Шлюз p50", value: (g) => fmt.ms(g.overhead_p50) },
          ]}
        />
      </ChartCard>
    </>
  );
}

interface Column {
  label: string;
  value: (g: GroupRow) => string;
  // bar рисует под значением полосу относительно наибольшего в столбце.
  bar?: (g: GroupRow) => number;
  color?: string;
}

function Table({ rows, columns, loading, onPick }: { rows: GroupRow[]; columns: Column[]; loading?: boolean; onPick?: (g: GroupRow) => void }) {
  if (loading) return <Skeleton className="m-4 h-32" />;
  if (!rows.length) return <ChartEmpty height={120} />;
  const maxes = columns.map((col) => (col.bar ? Math.max(...rows.map(col.bar), 1e-9) : 0));
  return (
    <div className="no-scrollbar overflow-x-auto pb-2 pt-2">
      <table className="w-full min-w-[640px] text-13">
        <thead>
          <tr className="text-12 text-muted-foreground">
            <th className="px-4 py-2 text-left font-normal">Модель</th>
            {columns.map((col) => (
              <th key={col.label} className="px-3 py-2 text-right font-normal">
                {col.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((g) => (
            <tr key={g.key} onClick={() => onPick?.(g)} className={cn("border-t border-border-soft transition-colors", onPick && "cursor-pointer hover:bg-accent/60")}>
              <td className="max-w-[220px] truncate px-4 py-2 font-medium">{groupLabel(g.key, g.label)}</td>
              {columns.map((col, i) => (
                <td key={col.label} className="px-3 py-2 text-right tabular-nums">
                  {col.value(g)}
                  {col.bar && (
                    <div className="ml-auto mt-1 h-1 w-20 overflow-hidden rounded-full bg-accent">
                      <div className="bar-grow h-full rounded-full" style={{ width: `${(col.bar(g) / maxes[i]) * 100}%`, background: col.color ?? "var(--brand)" }} />
                    </div>
                  )}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const decisionMetric: Record<Decision, (m: Metrics) => number> = { external: (m) => m.external, mask: (m) => m.masked, local: (m) => m.local, block: (m) => m.blocked };

function Security(c: Ctx) {
  const teams = useGrouped(c, "team", "blocked", 8, false);
  const keys = useGrouped(c, "key", "blocked", 8, false);
  const hourly = useHourly(c, { decision: "block" });
  const t = c.total?.total;
  const p = c.compare ? c.total?.previous?.total : undefined;
  const found = (m?: Metrics) => (m ? classes.reduce((s, k) => s + (m.findings[k] ?? 0), 0) : 0);
  const kept = (m?: Metrics) => (m && m.requests ? (m.masked + m.local + m.blocked) / m.requests : 0);
  return (
    <>
      <div className={grid4}>
        <Kpi index={0} icon={<ShieldCheck />} label="Защищено" value={fmt.pct(kept(t))} now={kept(t)} before={p && kept(p)} hint="не ушло наружу в исходном виде" spark={spark(c.total, kept)} color="var(--local)" loading={c.loading} />
        <Kpi index={1} label="Заблокировано" value={fmt.count(t?.blocked ?? 0)} now={t?.blocked} before={p?.blocked} good="down" hint={`${fmt.pct(t?.blocked_share ?? 0)} запросов`} spark={spark(c.total, (m) => m.blocked)} color="var(--block)" loading={c.loading} onClick={() => c.open({ decision: "block" })} />
        <Kpi index={2} label="Замаскировано" value={fmt.count(t?.masked ?? 0)} now={t?.masked} before={p?.masked} hint={`${fmt.pct(t?.masked_share ?? 0)} запросов`} spark={spark(c.total, (m) => m.masked)} color="var(--mask)" loading={c.loading} onClick={() => c.open({ decision: "mask" })} />
        <Kpi index={3} label="Находок" value={fmt.short(found(t))} now={found(t)} before={p && found(p)} hint={`в ${fmt.count(t?.with_findings ?? 0)} запросах`} spark={spark(c.total, found)} color="var(--waiting)" loading={c.loading} />
      </div>
      <ChartCard index={4} title="Решения шлюза" hint="Куда направлен запрос после проверки">
        <TimeChart kind="bar" stacked rows={metricRows(c.total, decisionMetric)} lines={decisions.map((d) => ({ key: d, label: decisionLabel[d], color: decisionColor[d] }))} step={c.base.step!} format={fmt.count} axisFormat={fmt.short} onPick={(t, key) => c.open(key ? { decision: key } : {}, { t, step: c.base.step! })} />
      </ChartCard>
      <div className={grid2}>
        <ChartCard index={5} title="Находки по классам" hint="Сколько раз проверка нашла данные каждого класса">
          <Donut centerLabel="находок" format={fmt.count} slices={classes.map((k) => ({ key: k, label: classLabel[k], value: t?.findings[k] ?? 0, color: classColor[k] }))} onPick={(k) => c.open({ class: k })} />
        </ChartCard>
        <ChartCard index={6} title="Находки по времени">
          <TimeChart
            kind="area"
            stacked
            height={200}
            rows={metricRows(c.total, Object.fromEntries(classes.map((k) => [k, (m: Metrics) => m.findings[k] ?? 0])))}
            lines={classes.map((k: DataClass) => ({ key: k, label: classLabel[k], color: classColor[k] }))}
            step={c.base.step!}
            format={fmt.count}
            axisFormat={fmt.short}
            onPick={(t, key) => c.open(key ? { class: key } : {}, { t, step: c.base.step! })}
          />
        </ChartCard>
      </div>
      <div className={grid2}>
        <ChartCard index={7} title="Доля маскирования и блокировок" hint="От всех запросов за отрезок">
          <TimeChart
            kind="line"
            height={200}
            rows={metricRows(c.total, { mask: (m) => m.masked_share, block: (m) => m.blocked_share })}
            lines={[
              { key: "mask", label: "Замаскировано", color: "var(--mask)" },
              { key: "block", label: "Заблокировано", color: "var(--block)" },
            ]}
            step={c.base.step!}
            format={fmt.pct}
          />
        </ChartCard>
        <ChartCard index={8} title="Когда случаются блокировки" hint={`День недели × час, местное время${hourly.clipped ? "; последние 60 дней периода" : ""}`}>
          {hourly.data ? <HourHeatmap points={hourly.data.points} pick={(m) => m.blocked} format={fmt.count} unit="Блокировки" color="var(--block)" /> : <Skeleton className="h-[220px]" />}
        </ChartCard>
      </div>
      <div className={grid2}>
        <ChartCard index={9} title="Команды с блокировками">
          <BarList format={fmt.count} color="var(--block)" rows={bars(teams.data, (m) => m.blocked, (g) => `${fmt.pct(g.blocked_share)} запросов`)} onPick={(k) => c.open({ team: k, decision: "block" })} empty="Блокировок не было" />
        </ChartCard>
        <ChartCard index={10} title="Ключи с блокировками">
          <BarList format={fmt.count} color="var(--block)" rows={bars(keys.data, (m) => m.blocked, (g) => `${fmt.pct(g.blocked_share)} запросов`)} onPick={(k) => c.open({ key_id: k, decision: "block" })} empty="Блокировок не было" />
        </ChartCard>
      </div>
    </>
  );
}

function Reliability(c: Ctx) {
  const models = useGrouped(c, "model", "requests", 20, false);
  const byModel = useGrouped(c, "model", "errors", 6);
  const t = c.total?.total;
  const p = c.compare ? c.total?.previous?.total : undefined;
  const { rows, lines } = groupRows(byModel.data, (m) => m.errors);
  return (
    <>
      <div className={grid4}>
        <Kpi index={0} icon={<AlertTriangle />} label="Доля сбоев" value={fmt.pct(t?.error_rate ?? 0)} now={t?.error_rate} before={p?.error_rate} good="down" hint="ответы с кодом от 500" spark={spark(c.total, (m) => m.error_rate)} color="var(--block)" loading={c.loading} onClick={() => c.open({ status: "5xx" })} />
        <Kpi index={1} label="Сбои" value={fmt.count(t?.errors ?? 0)} now={t?.errors} before={p?.errors} good="down" hint={`отказов клиенту: ${fmt.count(t?.rejected ?? 0)}`} spark={spark(c.total, (m) => m.errors)} color="var(--block)" loading={c.loading} />
        <Kpi index={2} label="Резервные переходы" value={fmt.count(t?.fallbacks ?? 0)} now={t?.fallbacks} before={p?.fallbacks} good="down" hint="ответила резервная модель" spark={spark(c.total, (m) => m.fallbacks)} color="var(--waiting)" loading={c.loading} />
        <Kpi index={3} label="Отключения моделей" value={fmt.count(t?.breaker_open ?? 0)} now={t?.breaker_open} before={p?.breaker_open} good="down" hint="запросов, заставших модель отключённой" spark={spark(c.total, (m) => m.breaker_open)} color="var(--mask)" loading={c.loading} />
      </div>
      <ChartCard index={4} title="Доля сбоев" hint="Пунктир — прошлый период">
        <TimeChart rows={metricRows(c.total, { rate: (m) => m.error_rate })} previous={prevRows(c, { rate: (m) => m.error_rate })} lines={[{ key: "rate", label: "Доля сбоев", color: "var(--block)" }]} step={c.base.step!} format={fmt.pct} onPick={(t) => c.open({ status: "5xx" }, { t, step: c.base.step! })} />
      </ChartCard>
      <div className={grid2}>
        <ChartCard index={5} title="Сбои по моделям">
          {byModel.isLoading ? <Skeleton className="h-[230px]" /> : <TimeChart kind="bar" stacked height={200} rows={rows} lines={lines} step={c.base.step!} format={fmt.count} onPick={(t, key) => c.open({ status: "5xx", ...(key && key !== "__other__" ? { model: key } : {}) }, { t, step: c.base.step! })} />}
        </ChartCard>
        <ChartCard index={6} title="Резервные переходы и отключения" hint="Сколько запросов обслужила резервная модель и сколько застали основную отключённой">
          <TimeChart
            kind="bar"
            height={200}
            rows={metricRows(c.total, { fallbacks: (m) => m.fallbacks, breaker: (m) => m.breaker_open })}
            lines={[
              { key: "fallbacks", label: "Резервные переходы", color: "var(--waiting)" },
              { key: "breaker", label: "Отключения", color: "var(--mask)" },
            ]}
            step={c.base.step!}
            format={fmt.count}
          />
        </ChartCard>
      </div>
      <ChartCard index={7} title="Надёжность по моделям" flush actions={<Hint text="Доля сбоев считается от всех запросов к модели за период"><span className="cursor-help text-12 text-muted-foreground underline decoration-dotted">как считается</span></Hint>}>
        <Table
          loading={models.isLoading}
          rows={models.data?.groups.filter((g) => g.key !== "__other__") ?? []}
          onPick={(g) => c.open({ model: g.key, status: "error" })}
          columns={[
            { label: "Запросы", value: (g) => fmt.count(g.requests) },
            { label: "Сбои", value: (g) => fmt.count(g.errors) },
            { label: "Доля сбоев", value: (g) => fmt.pct(g.error_rate), bar: (g) => g.error_rate, color: "var(--block)" },
            { label: "Отказы", value: (g) => fmt.count(g.rejected) },
            { label: "Как резервная", value: (g) => fmt.count(g.fallbacks) },
            { label: "Отключения", value: (g) => fmt.count(g.breaker_open) },
          ]}
        />
      </ChartCard>
    </>
  );
}
