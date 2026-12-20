// Общие части разделов аналитики, журнала и оповещений. Элементы управления
// берутся из библиотеки components/kit; здесь остаётся только то, чего в ней
// нет: общий запас загруженных данных, выбор периода панели, отметка изменения
// к прошлому периоду и снимаемая метка отбора.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ArrowDownRight, ArrowUpRight, Minus, X } from "lucide-react";
import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import "../../components/charts/charts.css";
import { DateRangePicker, Select, fromISODate, toISODate, type DateRangeValue, type Option } from "../../components/kit";
import { cn } from "../../lib/utils";
import { DAY, presets, type Period, type PresetValue } from "./period";

const client = new QueryClient({
  defaultOptions: { queries: { staleTime: 30_000, refetchOnWindowFocus: false, retry: 1 } },
});

// QueryBoundary даёт страницам общий запас загруженных данных.
export function QueryBoundary({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

// FilterSelect — список отбора: пустое значение означает «любое» и показывается
// подписью all. Значение, которого нет в списке (пришло из адресной строки),
// остаётся выбранным. Выбранный отбор подсвечивается.
export function FilterSelect({ value, onChange, options, all, label, className, disabled }: { value: string; onChange: (v: string) => void; options: Option[]; all?: string; label: string; className?: string; disabled?: boolean }) {
  const known = value && !options.some((o) => o.value === value) ? [{ value, label: value }, ...options] : options;
  return (
    <Select
      aria-label={label}
      placeholder={label}
      value={value}
      onChange={onChange}
      disabled={disabled}
      options={all ? [{ value: "", label: all }, ...known] : known}
      className={cn("w-auto min-w-0 max-w-full", value && all && "border-brand/40 bg-brand-tint", className)}
    />
  );
}

const CUSTOM = "custom";

// PeriodPicker — выбор периода: готовый отрезок из списка или свой диапазон в календаре.
export function PeriodPicker({ period, onChange, max = 400 }: { period: Period; onChange: (next: { preset: PresetValue } | { from: Date; to: Date }) => void; max?: number }) {
  // Конец периода не включается, поэтому в календаре отмечается предыдущий день.
  const current: DateRangeValue = { from: toISODate(period.from), to: toISODate(new Date(period.to.getTime() - 1)) };
  const [draft, setDraft] = useState(current);
  const [tooLong, setTooLong] = useState(false);
  useEffect(() => {
    setDraft(current);
    setTooLong(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current.from, current.to]);
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <Select
        aria-label="Период"
        className="w-auto"
        value={period.preset || CUSTOM}
        onChange={(v) => v !== CUSTOM && onChange({ preset: v as PresetValue })}
        options={[...presets.map((p) => ({ value: p.value as string, label: p.label })), { value: CUSTOM, label: "Свой период", disabled: !!period.preset }]}
      />
      <DateRangePicker
        aria-label="Даты периода"
        className={cn("w-auto", tooLong && "border-block")}
        value={draft}
        max={toISODate(new Date())}
        onChange={(v) => {
          setDraft(v);
          const from = fromISODate(v.from);
          const to = fromISODate(v.to);
          if (!v.from && !v.to) return onChange({ preset: "30d" });
          if (!from || !to) return;
          const long = (to.getTime() - from.getTime()) / DAY > max;
          setTooLong(long);
          if (!long) onChange({ from, to: new Date(to.getTime() + DAY) });
        }}
      />
      {tooLong && <span className="text-12 text-block">Не больше {max} дней</span>}
    </div>
  );
}
// Delta — изменение показателя к прошлому периоду. good задаёт, какое
// направление считать хорошим: рост запросов — нейтрален, рост ошибок — плох.
export function Delta({ now, before, good, className }: { now: number; before?: number; good?: "up" | "down"; className?: string }) {
  if (before === undefined) return null;
  if (!before) return <span className={cn("text-12 text-muted-foreground", className)}>{now ? "раньше не было" : "без изменений"}</span>;
  const change = (now - before) / before;
  const flat = Math.abs(change) < 0.005;
  const up = change > 0;
  const tone = flat || !good ? "text-muted-foreground bg-accent" : (good === "up") === up ? "text-local bg-local/12" : "text-block bg-block/12";
  const Icon = flat ? Minus : up ? ArrowUpRight : ArrowDownRight;
  const abs = Math.abs(change) * 100;
  return (
    <span className={cn("inline-flex h-5 items-center gap-0.5 rounded-md px-1 text-11 font-medium tabular-nums", tone, className)}>
      <Icon className="size-3" />
      {abs >= 1000 ? "×" + Math.round(abs / 100 + 1) : abs.toFixed(abs < 10 ? 1 : 0).replace(".", ",") + "%"}
    </span>
  );
}

export function Skel({ className, style }: { className?: string; style?: CSSProperties }) {
  return <div className={cn("skeleton", className)} style={style} />;
}

// Chip — снимаемый признак отбора.
export function Chip({ children, onRemove }: { children: ReactNode; onRemove?: () => void }) {
  return (
    <span className="inline-flex h-6 max-w-full items-center gap-1 rounded-md bg-brand-tint pl-2 pr-0.5 text-12 text-foreground">
      <span className="truncate">{children}</span>
      {onRemove ? (
        <button type="button" aria-label="Убрать" onClick={onRemove} className="inline-flex size-5 items-center justify-center rounded text-muted-foreground hover:bg-tint hover:text-foreground">
          <X className="size-3" />
        </button>
      ) : (
        <span className="w-1.5" />
      )}
    </span>
  );
}
