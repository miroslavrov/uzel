import { keepPreviousData, useQuery } from "@tanstack/react-query";
import type { CSSProperties, ReactNode } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { Sparkline } from "../../components/charts/TimeChart";
import { cn } from "../../lib/utils";
import { analyticsApi, query, type AlertKind, type Filter, type SeriesQuery, type Step } from "./api";
import { stepMs } from "./period";
import { Delta, Skeleton } from "./ui";

export function useSeries(q: SeriesQuery, enabled = true) {
  return useQuery({ queryKey: ["series", q], queryFn: () => analyticsApi.series(q), placeholderData: keepPreviousData, enabled });
}

export function useFacets() {
  return useQuery({ queryKey: ["facets"], queryFn: analyticsApi.facets, staleTime: 5 * 60_000 }).data;
}

// useJournalLink возвращает переход в журнал с отбором. bucket — начало
// отрезка графика: период журнала сужается до этого отрезка.
export function useJournalLink(base: Filter) {
  const navigate = useNavigate();
  return (extra: Filter = {}, bucket?: { t: string; step: Step | "" }) => {
    const f: Filter = { ...base, ...extra };
    if (bucket?.step) {
      const start = new Date(bucket.t).getTime();
      // Отрезок не выходит за выбранный период.
      f.from = new Date(Math.max(start, base.from ? new Date(base.from).getTime() : 0)).toISOString();
      f.to = new Date(Math.min(start + stepMs[bucket.step], base.to ? new Date(base.to).getTime() : Infinity)).toISOString();
    }
    navigate(`/journal?${query(f)}`);
  };
}

// useParam — одно значение в адресной строке.
export function useParam(name: string, fallback = ""): [string, (v: string) => void] {
  const [params, setParams] = useSearchParams();
  return [
    params.get(name) ?? fallback,
    (v) =>
      setParams(
        (prev) => {
          const p = new URLSearchParams(prev);
          if (v && v !== fallback) p.set(name, v);
          else p.delete(name);
          return p;
        },
        { replace: true },
      ),
  ];
}

// Kpi — карточка показателя: значение, изменение к прошлому периоду и мини-график.
export function Kpi({ label, value, now, before, good, hint, spark, color, index = 0, loading, onClick, icon }: { label: string; value: string; now?: number; before?: number; good?: "up" | "down"; hint?: ReactNode; spark?: number[]; color?: string; index?: number; loading?: boolean; onClick?: () => void; icon?: ReactNode }) {
  const Tag = onClick ? "button" : "div";
  return (
    <Tag onClick={onClick} className={cn("chart-rise lift relative flex min-w-0 flex-col overflow-hidden rounded-xl border border-border bg-card text-left", onClick && "hover:border-brand/40")} style={{ "--i": index } as CSSProperties}>
      <div className="px-4 pt-3.5">
        <div className="flex items-center gap-1.5 text-12 text-muted-foreground [&_svg]:size-3.5">
          {icon}
          <span className="truncate">{label}</span>
        </div>
        {loading ? (
          <Skeleton className="mt-2 h-7 w-24" />
        ) : (
          <div className="mt-1 flex flex-wrap items-baseline gap-x-2 gap-y-1">
            <span className="text-24 font-medium tabular-nums">{value}</span>
            {now !== undefined && <Delta now={now} before={before} good={good} />}
          </div>
        )}
        <div className="mt-0.5 min-h-4 truncate text-12 text-muted-foreground">{!loading && hint}</div>
      </div>
      <div className="mt-auto pt-1">{spark ? <Sparkline values={spark} color={color} /> : <div className="h-3" />}</div>
    </Tag>
  );
}

export const kindLabel: Record<AlertKind, string> = {
  spend: "Расход выше порога",
  budget: "Бюджет израсходован",
  error_rate: "Доля ошибок модели",
  block_spike: "Всплеск блокировок",
};

export const groupOptions = [
  { value: "model", label: "По моделям" },
  { value: "provider", label: "По поставщикам" },
  { value: "team", label: "По командам" },
  { value: "project", label: "По проектам" },
  { value: "key", label: "По ключам" },
];
