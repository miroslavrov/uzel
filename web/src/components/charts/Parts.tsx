import { useState, type CSSProperties, type ReactNode } from "react";
import { Cell, Pie, PieChart, ResponsiveContainer, Tooltip } from "recharts";
import { cn } from "../../lib/utils";
import type { Point } from "../../pages/analytics/api";
import { ChartEmpty, TooltipBox } from "./Card";
import { fmt, type Format } from "./theme";

export interface Slice {
  key: string;
  label: string;
  value: number;
  color: string;
}

// Donut — кольцевая диаграмма с итогом в центре и легендой, отключающей доли.
export function Donut({ slices, format, centerLabel, onPick, size = 168 }: { slices: Slice[]; format: Format; centerLabel: string; onPick?: (key: string) => void; size?: number }) {
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [hover, setHover] = useState<string | null>(null);
  const shown = slices.filter((s) => !hidden.has(s.key) && s.value > 0);
  const total = shown.reduce((s, x) => s + x.value, 0);
  if (!slices.some((s) => s.value > 0)) return <ChartEmpty height={size} />;
  const active = shown.find((s) => s.key === hover);
  return (
    <div className="@container">
    <div className="flex flex-col items-center gap-4 @[380px]:flex-row">
      <div className="relative shrink-0" style={{ width: size, height: size }}>
        <ResponsiveContainer>
          <PieChart>
            <Tooltip content={() => null} />
            <Pie data={shown} dataKey="value" nameKey="label" innerRadius="68%" outerRadius="100%" paddingAngle={shown.length > 1 ? 2 : 0} cornerRadius={4} stroke="none" startAngle={90} endAngle={-270} animationDuration={800} onMouseLeave={() => setHover(null)}>
              {shown.map((s) => (
                <Cell key={s.key} fill={s.color} opacity={hover && hover !== s.key ? 0.35 : 1} cursor={onPick ? "pointer" : undefined} onMouseEnter={() => setHover(s.key)} onClick={() => onPick?.(s.key)} />
              ))}
            </Pie>
          </PieChart>
        </ResponsiveContainer>
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center">
          <div className="text-18 font-medium tabular-nums">{format(active ? active.value : total)}</div>
          <div className="max-w-[60%] truncate text-11 text-muted-foreground">{active ? active.label : centerLabel}</div>
        </div>
      </div>
      <div className="w-full min-w-0 flex-1 space-y-0.5">
        {slices.map((s) => {
          const off = hidden.has(s.key);
          return (
            <div key={s.key} className={cn("flex h-7 items-center gap-2 rounded-md px-1.5 text-13 transition-colors", hover === s.key && "bg-accent")} onMouseEnter={() => !off && setHover(s.key)} onMouseLeave={() => setHover(null)}>
              <button
                type="button"
                aria-pressed={!off}
                aria-label={off ? "Показать" : "Скрыть"}
                onClick={() =>
                  setHidden((prev) => {
                    const next = new Set(prev);
                    if (next.has(s.key)) next.delete(s.key);
                    else if (shown.length > 1) next.add(s.key);
                    return next;
                  })
                }
                className="size-2.5 shrink-0 rounded-sm transition-transform hover:scale-125"
                style={{ background: off ? "var(--tint)" : s.color }}
              />
              <button type="button" disabled={!onPick} onClick={() => onPick?.(s.key)} className={cn("min-w-0 flex-1 truncate text-left enabled:hover:underline", off && "text-disabled line-through")}>
                {s.label}
              </button>
              <span className="tabular-nums text-muted-foreground">{off ? "—" : fmt.pct(total ? s.value / total : 0)}</span>
              <span className="w-[72px] text-right tabular-nums">{format(s.value)}</span>
            </div>
          );
        })}
      </div>
    </div>
    </div>
  );
}

// BarList — перечень первых значений с полосой доли. Нажатие ведёт в журнал.
export function BarList({ rows, format, color = "var(--brand)", onPick, empty = "Нет данных" }: { rows: { key: string; label: string; value: number; hint?: ReactNode; color?: string }[]; format: Format; color?: string; onPick?: (key: string) => void; empty?: string }) {
  const max = Math.max(...rows.map((r) => r.value), 0);
  if (!rows.length || max <= 0) return <ChartEmpty height={120}>{empty}</ChartEmpty>;
  return (
    <div className="space-y-1">
      {rows.map((r, i) => (
        <button
          key={r.key}
          type="button"
          disabled={!onPick || r.key === "__other__"}
          onClick={() => onPick?.(r.key)}
          className="group relative flex h-8 w-full items-center gap-3 overflow-hidden rounded-md px-2 text-left text-13 enabled:hover:bg-accent touch:h-10"
        >
          <span className="bar-grow absolute inset-y-1 left-0 rounded-md opacity-[0.14]" style={{ width: `${Math.max((r.value / max) * 100, 1.5)}%`, background: r.color ?? color, animationDelay: `${i * 40}ms` } as CSSProperties} />
          <span className="relative min-w-0 flex-1 truncate">{r.label}</span>
          {r.hint && <span className="relative shrink-0 text-12 text-muted-foreground max-sm:hidden">{r.hint}</span>}
          <span className="relative shrink-0 tabular-nums">{format(r.value)}</span>
        </button>
      ))}
    </div>
  );
}

const weekdays = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];
const weekdaysFull = ["понедельник", "вторник", "среда", "четверг", "пятница", "суббота", "воскресенье"];

function shade(v: number, max: number, color: string) {
  if (!v || max <= 0) return "var(--accent)";
  // Корень сглаживает разброс: редкие часы не сливаются с пустыми.
  const k = 0.16 + 0.84 * Math.sqrt(v / max);
  return `color-mix(in srgb, ${color} ${Math.round(k * 100)}%, transparent)`;
}

// HourHeatmap — тепловая карта «день недели × час» по почасовому ряду.
// Часы и дни недели считаются по местному времени зрителя.
export function HourHeatmap({ points, pick, format, color = "var(--brand)", unit }: { points: Point[]; pick: (p: Point) => number; format: Format; color?: string; unit: string }) {
  const [tip, setTip] = useState<{ d: number; h: number; x: number; y: number } | null>(null);
  const cells = Array.from({ length: 7 }, () => new Array<number>(24).fill(0));
  for (const p of points) {
    if (p.group) continue;
    const t = new Date(p.t);
    cells[(t.getDay() + 6) % 7][t.getHours()] += pick(p);
  }
  const max = Math.max(...cells.flat());
  if (max <= 0) return <ChartEmpty height={200} />;
  return (
    <div className="relative" onMouseLeave={() => setTip(null)}>
      <div className="no-scrollbar overflow-x-auto">
        <div className="grid min-w-[520px] gap-[3px]" style={{ gridTemplateColumns: "24px repeat(24, minmax(0, 1fr))" }}>
          {cells.map((row, d) => [
            <div key={`l${d}`} className="flex items-center text-11 text-muted-foreground">
              {weekdays[d]}
            </div>,
            ...row.map((v, h) => (
              <div
                key={`${d}-${h}`}
                className="cell-in aspect-square min-h-[14px] rounded-[4px] transition-transform hover:scale-110 hover:ring-1 hover:ring-foreground/40"
                style={{ background: shade(v, max, color), animationDelay: `${(d + h) * 8}ms` }}
                onMouseEnter={(e) => {
                  const box = e.currentTarget.getBoundingClientRect();
                  const host = e.currentTarget.closest(".relative")!.getBoundingClientRect();
                  setTip({ d, h, x: box.left - host.left + box.width / 2, y: box.top - host.top });
                }}
              />
            )),
          ])}
          <div />
          {Array.from({ length: 24 }, (_, h) => (
            <div key={h} className="pt-1 text-center text-11 tabular-nums text-muted-foreground">
              {h % 3 === 0 ? String(h).padStart(2, "0") : ""}
            </div>
          ))}
        </div>
      </div>
      <Scale color={color} max={max} format={format} />
      {tip && (
        <div className="pointer-events-none absolute z-20 -translate-x-1/2 -translate-y-full pb-2" style={{ left: tip.x, top: tip.y }}>
          <TooltipBox title={`${weekdaysFull[tip.d]}, ${String(tip.h).padStart(2, "0")}:00–${String((tip.h + 1) % 24).padStart(2, "0")}:00`} rows={[{ label: unit, value: format(cells[tip.d][tip.h]), color }]} />
        </div>
      )}
    </div>
  );
}

function Scale({ color, max, format }: { color: string; max: number; format: Format }) {
  return (
    <div className="mt-3 flex items-center justify-end gap-1.5 text-11 text-muted-foreground">
      <span>0</span>
      {[0, 0.1, 0.3, 0.6, 1].map((k) => (
        <span key={k} className="size-3 rounded-[3px]" style={{ background: shade(k * max, max, color) }} />
      ))}
      <span>{format(max)}</span>
    </div>
  );
}

const monthShort = new Intl.DateTimeFormat("ru-RU", { month: "short", timeZone: "UTC" });
const dayFull = new Intl.DateTimeFormat("ru-RU", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });

// YearCalendar — календарь активности по дням за год: столбец — неделя, строка — день недели.
export function YearCalendar({ points, to, pick, format, color = "var(--local)", unit, onPick }: { points: Point[]; to: string; pick: (p: Point) => number; format: Format; color?: string; unit: string; onPick?: (day: string) => void }) {
  const [tip, setTip] = useState<{ day: string; v: number; x: number; y: number } | null>(null);
  const values = new Map<string, number>();
  for (const p of points) if (!p.group) values.set(p.t.slice(0, 10), pick(p));
  const DAY = 86400_000;
  const end = new Date(new Date(to).getTime() - 1);
  const last = Date.UTC(end.getUTCFullYear(), end.getUTCMonth(), end.getUTCDate());
  // Первый столбец начинается с понедельника.
  let start = last - 52 * 7 * DAY;
  start -= ((new Date(start).getUTCDay() + 6) % 7) * DAY;
  const weeks: { day: string; v: number }[][] = [];
  for (let t = start; t <= last; t += DAY) {
    const i = Math.floor((t - start) / (7 * DAY));
    (weeks[i] ??= []).push({ day: new Date(t).toISOString().slice(0, 10), v: values.get(new Date(t).toISOString().slice(0, 10)) ?? 0 });
  }
  const max = Math.max(...Array.from(values.values()), 0);
  if (max <= 0) return <ChartEmpty height={150} />;
  return (
    <div className="relative" onMouseLeave={() => setTip(null)}>
      <div className="no-scrollbar overflow-x-auto pb-1">
        <div className="inline-flex min-w-full gap-[3px]">
          <div className="flex shrink-0 flex-col gap-[3px] pr-1 pt-[18px] text-11 text-muted-foreground">
            {weekdays.map((w, i) => (
              <div key={w} className="flex h-[13px] items-center">
                {i % 2 === 0 ? w : ""}
              </div>
            ))}
          </div>
          {weeks.map((week, wi) => {
            const first = new Date(week[0].day + "T00:00:00Z");
            const newMonth = first.getUTCDate() <= 7;
            return (
              <div key={wi} className="flex flex-1 flex-col gap-[3px]" style={{ minWidth: 13 }}>
                <div className="h-[15px] whitespace-nowrap text-11 text-muted-foreground">{newMonth ? monthShort.format(first).replace(".", "") : ""}</div>
                {week.map((c) => (
                  <button
                    key={c.day}
                    type="button"
                    aria-label={`${c.day}: ${format(c.v)}`}
                    disabled={!onPick || !c.v}
                    onClick={() => onPick?.(c.day)}
                    className="cell-in h-[13px] rounded-[3px] transition-transform enabled:cursor-pointer enabled:hover:scale-125 enabled:hover:ring-1 enabled:hover:ring-foreground/40"
                    style={{ background: shade(c.v, max, color), animationDelay: `${wi * 6}ms` }}
                    onMouseEnter={(e) => {
                      const box = e.currentTarget.getBoundingClientRect();
                      const host = e.currentTarget.closest(".relative")!.getBoundingClientRect();
                      setTip({ day: c.day, v: c.v, x: Math.min(Math.max(box.left - host.left + box.width / 2, 110), host.width - 110), y: box.top - host.top });
                    }}
                  />
                ))}
              </div>
            );
          })}
        </div>
      </div>
      <Scale color={color} max={max} format={format} />
      {tip && (
        <div className="pointer-events-none absolute z-20 -translate-x-1/2 -translate-y-full pb-2" style={{ left: tip.x, top: tip.y }}>
          <TooltipBox title={dayFull.format(new Date(tip.day + "T00:00:00Z"))} rows={[{ label: unit, value: format(tip.v), color }]} />
        </div>
      )}
    </div>
  );
}
