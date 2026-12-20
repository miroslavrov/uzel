import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, ArrowRight, Bell, Coins, RefreshCw, ShieldCheck, Timer } from "lucide-react";
import { useMemo, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { ChartCard, ChartEmpty } from "../components/charts/Card";
import { BarList, Donut } from "../components/charts/Parts";
import { groupLabel, metricRows, TimeChart } from "../components/charts/TimeChart";
import { decisionColor, fmt } from "../components/charts/theme";
import { Button, Empty, ErrorNote, Page, Pill, Segmented } from "../components/ui";
import { api } from "../lib/api";
import { decisionLabel, decisions } from "../lib/labels";
import { useSession } from "../lib/session";
import { cn } from "../lib/utils";
import { EventRow } from "./analytics/Alerts";
import { analyticsApi, type Filter, type GroupBy, type Metrics, type Series } from "./analytics/api";
import { range, stepFor, usePeriod } from "./analytics/period";
import { Kpi, useJournalLink, useParam, useSeries } from "./analytics/shared";
import { PeriodPicker, QueryBoundary, Skeleton } from "./analytics/ui";

export function Overview() {
  return (
    <QueryBoundary>
      <OverviewPage />
    </QueryBoundary>
  );
}

const decisionMetric = { external: (m: Metrics) => m.external, mask: (m: Metrics) => m.masked, local: (m: Metrics) => m.local, block: (m: Metrics) => m.blocked };

function spark(s: Series | undefined, pick: (m: Metrics) => number) {
  return metricRows(s, { v: pick }).map((r) => Number(r.v));
}

function OverviewPage() {
  const { period, setPeriod } = usePeriod("30d");
  const { can } = useSession();
  const qc = useQueryClient();
  const filter: Filter = useMemo(() => range(period), [period]);
  const step = stepFor(period);
  const total = useSeries({ ...filter, step, compare: true });
  const open = useJournalLink(filter);
  const [chart, setChart] = useParam("chart", "requests");
  const [top, setTop] = useParam("top", "team");
  const tops = useSeries({ ...filter, group: top as GroupBy, order: "cost", top: 6 });
  const byModel = useSeries({ ...filter, group: "model", order: "requests", top: 30 });

  const s = total.data;
  const t = s?.total;
  const p = s?.previous?.total;
  const kept = (m?: Metrics) => (m && m.requests ? (m.masked + m.local + m.blocked) / m.requests : 0);
  const search = `?${new URLSearchParams(filter as Record<string, string>)}`;

  return (
    <Page
      wide
      title="Обзор"
      description="Сколько запросов прошло через шлюз, какие решения он принял и во что обошлись модели."
      actions={
        <>
          <PeriodPicker period={period} onChange={setPeriod} />
          <Button variant="outline" size="icon" aria-label="Обновить" onClick={() => qc.invalidateQueries()}>
            <RefreshCw className={cn(total.isFetching && "animate-spin")} />
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <ErrorNote>{total.error instanceof Error ? total.error.message : ""}</ErrorNote>
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <Kpi index={0} icon={<Activity />} label="Запросы" value={fmt.short(t?.requests ?? 0)} now={t?.requests} before={p?.requests} hint={`${fmt.short((t?.tokens_in ?? 0) + (t?.tokens_out ?? 0))} токенов`} spark={spark(s, (m) => m.requests)} loading={total.isLoading} onClick={() => open()} />
          <Kpi index={1} icon={<Coins />} label="Расходы" value={fmt.rub(t?.cost ?? 0)} now={t?.cost} before={p?.cost} good="down" hint="на внешние модели" spark={spark(s, (m) => m.cost)} color="var(--waiting)" loading={total.isLoading} />
          <Kpi index={2} icon={<ShieldCheck />} label="Защищено" value={fmt.pct(kept(t))} now={kept(t)} before={p && kept(p)} hint={`заблокировано ${fmt.count(t?.blocked ?? 0)}, с маской ${fmt.count(t?.masked ?? 0)}`} spark={spark(s, kept)} color="var(--local)" loading={total.isLoading} />
          <Kpi index={3} icon={<Timer />} label="Задержка p95" value={fmt.ms(t?.p95 ?? 0)} now={t?.p95} before={p?.p95} good="down" hint={`сбоев ${fmt.pct(t?.error_rate ?? 0)}`} spark={spark(s, (m) => m.p95)} color="var(--mask)" loading={total.isLoading} onClick={() => open({ status: "5xx" })} />
        </div>

        {t && t.requests === 0 && !p?.requests ? (
          <div className="rounded-xl border border-border bg-card">
            <Empty icon={<Activity />} title="Запросов за период нет" hint="Выпустите ключ в разделе «Ключи» и направьте инструмент на адрес шлюза — здесь появится статистика." />
          </div>
        ) : (
          <>
            <div className="grid gap-3 lg:grid-cols-3">
              <ChartCard
                index={4}
                className="lg:col-span-2"
                title={chart === "cost" ? "Расходы по времени" : "Запросы по времени"}
                hint="Пунктир — прошлый период. Нажатие на точку открывает журнал."
                actions={
                  <Segmented
                    label="Показатель"
                    value={chart}
                    onChange={setChart}
                    items={[
                      { value: "requests", label: "Запросы" },
                      { value: "cost", label: "Расходы" },
                    ]}
                  />
                }
              >
                {total.isLoading ? (
                  <Skeleton className="h-[270px]" />
                ) : chart === "cost" ? (
                  <TimeChart key="cost" rows={metricRows(s, { cost: (m) => m.cost })} previous={s?.previous && metricRows(s.previous, { cost: (m) => m.cost })} lines={[{ key: "cost", label: "Расходы", color: "var(--waiting)" }]} step={step} format={fmt.rub} axisFormat={fmt.rubAxis} onPick={(t) => open({}, { t, step })} />
                ) : (
                  <TimeChart key="req" kind="bar" stacked rows={metricRows(s, decisionMetric)} lines={decisions.map((d) => ({ key: d, label: decisionLabel[d], color: decisionColor[d] }))} step={step} format={fmt.count} axisFormat={fmt.short} onPick={(t, key) => open(key ? { decision: key } : {}, { t, step })} />
                )}
              </ChartCard>
              <ChartCard index={5} title="Решения шлюза" hint="Куда направлены запросы после проверки">
                {total.isLoading ? <Skeleton className="h-[200px]" /> : <Donut centerLabel="запросов" format={fmt.short} slices={decisions.map((d) => ({ key: d, label: decisionLabel[d], value: t ? decisionMetric[d](t) : 0, color: decisionColor[d] }))} onPick={(k) => open({ decision: k })} />}
              </ChartCard>
            </div>

            <div className="grid gap-3 lg:grid-cols-3">
              <ChartCard
                index={6}
                title="Первые по расходам"
                actions={
                  <Segmented
                    label="Разрез"
                    value={top}
                    onChange={setTop}
                    items={[
                      { value: "team", label: "Команды" },
                      { value: "key", label: "Ключи" },
                      { value: "model", label: "Модели" },
                    ]}
                  />
                }
              >
                {tops.isLoading ? (
                  <Skeleton className="h-[200px]" />
                ) : (
                  <BarList
                    key={top}
                    format={fmt.rub}
                    color="var(--waiting)"
                    empty="Расходов за период не было"
                    rows={(tops.data?.groups ?? []).map((g) => ({ key: g.key, label: groupLabel(g.key, g.label), value: g.cost, hint: `${fmt.short(g.requests)} запр.` }))}
                    onPick={(k) => open({ [top === "key" ? "key_id" : top]: k })}
                  />
                )}
                <More to={`/analytics${search}&tab=spend&by=${top}`}>Все расходы</More>
              </ChartCard>
              <ModelsCard index={7} series={byModel.data} />
              {can("alerts.read") ? <AlertsCard index={8} /> : <div />}
            </div>
          </>
        )}
      </div>
    </Page>
  );
}

function More({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="mt-3 inline-flex items-center gap-1 text-12 text-muted-foreground hover:text-foreground">
      {children}
      <ArrowRight className="size-3" />
    </Link>
  );
}

const stateView = {
  closed: { label: "работает", color: "var(--local)" },
  half_open: { label: "проверяется", color: "var(--waiting)" },
  open: { label: "отключена", color: "var(--block)" },
} as const;

// ModelsCard — состояние моделей: предохранитель сейчас и показатели за период.
function ModelsCard({ index, series }: { index: number; series?: Series }) {
  const { can } = useSession();
  const q = useQuery({ queryKey: ["models"], queryFn: api.models, refetchInterval: 30_000, enabled: can("models.read") });
  const stats = new Map((series?.groups ?? []).map((g) => [g.key, g]));
  const models = q.data?.models ?? [];
  return (
    <ChartCard index={index} title="Состояние моделей" hint="Сейчас и за выбранный период" flush>
      {q.isLoading ? (
        <Skeleton className="m-4 h-[200px]" />
      ) : models.length === 0 ? (
        <ChartEmpty height={160}>Модели не настроены</ChartEmpty>
      ) : (
        <div className="max-h-[300px] divide-y divide-border-soft overflow-y-auto pb-1 pt-2">
          {models.map((m) => {
            const st = m.disabled ? { label: "выключена", color: "var(--disabled)" } : stateView[q.data?.states?.[m.id] ?? "closed"];
            const g = stats.get(m.id);
            return (
              <Link key={m.id} to="/models" className="flex items-center gap-3 px-4 py-2 text-13 transition-colors hover:bg-accent/60">
                <span className={cn("size-2 shrink-0 rounded-full", st.label === "работает" && "pulse-dot")} style={{ background: st.color }} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{m.id}</span>
                  <span className="block truncate text-12 text-muted-foreground">
                    {st.label} · {m.zone === "local" ? "локальная зона" : "внешняя зона"}
                  </span>
                </span>
                <span className="shrink-0 text-right text-12 tabular-nums text-muted-foreground">
                  <span className="block text-foreground">{g ? fmt.ms(g.p95) : "—"}</span>
                  <span className={cn("block", g && g.error_rate > 0.05 && "text-block")}>{g ? `сбоев ${fmt.pct(g.error_rate)}` : "нет запросов"}</span>
                </span>
              </Link>
            );
          })}
        </div>
      )}
    </ChartCard>
  );
}

function AlertsCard({ index }: { index: number }) {
  const q = useQuery({ queryKey: ["alert-events", "latest"], queryFn: () => analyticsApi.events("", "", 5), refetchInterval: 60_000 });
  const rows = q.data?.items ?? [];
  return (
    <ChartCard index={index} title="Последние оповещения" actions={rows.length > 0 && <Pill tone="orange">{rows.length}</Pill>}>
      {q.isLoading ? (
        <Skeleton className="h-[200px]" />
      ) : rows.length === 0 ? (
        <div className="flex h-[160px] flex-col items-center justify-center gap-2 text-13 text-muted-foreground">
          <Bell className="size-5" />
          Правила не срабатывали
        </div>
      ) : (
        <div className="-my-2 divide-y divide-border-soft">
          {rows.map((e, i) => (
            <EventRow key={e.id} e={e} index={i} compact />
          ))}
        </div>
      )}
      <More to="/alerts?tab=history">Все оповещения</More>
    </ChartCard>
  );
}
