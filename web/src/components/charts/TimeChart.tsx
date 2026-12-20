import { useMemo, useState } from "react";
import { Area, Bar, CartesianGrid, ComposedChart, Line, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { Metrics, Series, Step } from "../../pages/analytics/api";
import { bucketLabel, tickLabel } from "../../pages/analytics/period";
import { ChartEmpty, Legend, TooltipBox } from "./Card";
import { colorAt, otherColor, type Format } from "./theme";

export interface SeriesLine {
  key: string;
  label: string;
  color: string;
}
export type Row = { t: string } & Record<string, number | string>;

// metricRows — ряды из показателей одного набора: по строке на отрезок времени.
export function metricRows(series: Series | undefined, pick: Record<string, (m: Metrics) => number>): Row[] {
  if (!series) return [];
  const byTime = new Map(series.points.filter((p) => !p.group).map((p) => [p.t, p]));
  return series.buckets.map((t) => {
    const p = byTime.get(t);
    const row: Row = { t };
    for (const [k, fn] of Object.entries(pick)) row[k] = p ? fn(p) : 0;
    return row;
  });
}

// groupRows — ряды по значениям разреза: один показатель, по ряду на группу.
export function groupRows(series: Series | undefined, pick: (m: Metrics) => number): { rows: Row[]; lines: SeriesLine[] } {
  if (!series) return { rows: [], lines: [] };
  const lines = series.groups.map((g, i) => ({ key: g.key, label: groupLabel(g.key, g.label), color: g.key === "__other__" ? otherColor : colorAt(i) }));
  const index = new Map(series.buckets.map((t, i) => [t, i]));
  const rows: Row[] = series.buckets.map((t) => {
    const row: Row = { t };
    for (const l of lines) row[l.key] = 0;
    return row;
  });
  for (const p of series.points) {
    const i = index.get(p.t);
    if (i !== undefined) rows[i][p.group] = pick(p);
  }
  return { rows, lines };
}

export const groupLabel = (key: string, label?: string) => (key === "__other__" ? "Прочие" : label || key || "не указано");

const PREV = "__prev";

// TimeChart — ряды по времени: области, линии или столбцы с накоплением.
// previous добавляет пунктиром первый ряд за прошлый период; onPick
// сообщает отрезок и ряд, по которому нажали.
export function TimeChart({
  rows,
  lines,
  step,
  kind = "area",
  stacked,
  format,
  axisFormat,
  previous,
  height = 240,
  onPick,
  legend = true,
  syncId,
}: {
  rows: Row[];
  lines: SeriesLine[];
  step: Step | "";
  kind?: "area" | "line" | "bar";
  stacked?: boolean;
  format: Format;
  axisFormat?: Format;
  previous?: Row[];
  height?: number;
  onPick?: (t: string, key?: string) => void;
  legend?: boolean;
  syncId?: string;
}) {
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const toggle = (key: string) =>
    setHidden((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else if (next.size < lines.length + (previous ? 1 : 0) - 1) next.add(key);
      return next;
    });
  const first = lines[0];
  const data = useMemo(() => {
    if (!previous || !first) return rows;
    return rows.map((r, i) => ({ ...r, [PREV]: previous[i]?.[first.key] ?? null }));
  }, [rows, previous, first]);

  const empty = rows.length === 0 || rows.every((r) => lines.every((l) => !r[l.key]));
  if (empty) return <ChartEmpty height={height + (legend ? 30 : 0)} />;
  const shown = lines.filter((l) => !hidden.has(l.key));
  const showPrev = previous && !hidden.has(PREV);
  const id = (key: string) => "g" + key.replace(/[^a-zA-Z0-9]/g, "_") + (syncId ?? "");

  return (
    <div>
      {legend && (lines.length > 1 || previous) && (
        <Legend
          className="mb-3"
          hidden={hidden}
          onToggle={toggle}
          items={[...lines, ...(previous && first ? [{ key: PREV, label: "Прошлый период", color: "var(--muted-foreground)", dashed: true }] : [])]}
        />
      )}
      <div className={onPick ? "chart-clickable" : undefined} style={{ height }}>
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart
            data={data}
            syncId={syncId}
            margin={{ top: 6, right: 6, bottom: 0, left: 0 }}
            barCategoryGap={rows.length > 40 ? 1 : "18%"}
            onClick={(e) => {
              const t = e?.activeLabel;
              if (onPick && typeof t === "string") onPick(t, shown.length === 1 ? shown[0].key : undefined);
            }}
          >
            <defs>
              {lines.map((l) => (
                <linearGradient key={l.key} id={id(l.key)} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={l.color} stopOpacity={stacked ? 0.55 : 0.28} />
                  <stop offset="100%" stopColor={l.color} stopOpacity={stacked ? 0.25 : 0.02} />
                </linearGradient>
              ))}
            </defs>
            <CartesianGrid vertical={false} strokeDasharray="3 4" />
            <XAxis dataKey="t" tickFormatter={(t) => tickLabel(t, step)} tickLine={false} axisLine={false} minTickGap={36} tickMargin={8} height={26} />
            <YAxis tickFormatter={axisFormat ?? format} tickLine={false} axisLine={false} width={52} tickMargin={4} allowDecimals={false} />
            <Tooltip
              isAnimationActive={false}
              cursor={kind === "bar" ? { fill: "var(--accent)" } : { strokeDasharray: "3 3" }}
              wrapperStyle={{ outline: "none", zIndex: 30 }}
              content={({ active, payload, label }) => {
                if (!active || !payload?.length) return null;
                const row = payload[0].payload as Row;
                const items = shown.map((l) => ({ label: l.label, value: format(Number(row[l.key] ?? 0)), color: l.color }));
                if (stacked && shown.length > 1) {
                  items.push({ label: "Всего", value: format(shown.reduce((s, l) => s + Number(row[l.key] ?? 0), 0)), color: "transparent" });
                }
                if (showPrev && row[PREV] != null) items.push({ label: "Прошлый период", value: format(Number(row[PREV])), color: "var(--muted-foreground)" });
                return <TooltipBox title={bucketLabel(String(label), step)} rows={items} footer={onPick ? "Нажмите, чтобы открыть журнал" : undefined} />;
              }}
            />
            {showPrev && <Line dataKey={PREV} stroke="var(--muted-foreground)" strokeWidth={1.5} strokeDasharray="4 4" dot={false} activeDot={false} isAnimationActive={false} connectNulls />}
            {shown.map((l) =>
              kind === "bar" ? (
                <Bar key={l.key} dataKey={l.key} stackId={stacked ? "s" : undefined} fill={l.color} radius={stacked ? 0 : [3, 3, 0, 0]} maxBarSize={36} animationDuration={700} animationEasing="ease-out" />
              ) : kind === "line" ? (
                <Line key={l.key} dataKey={l.key} type="monotone" stroke={l.color} strokeWidth={2} dot={false} activeDot={{ r: 4 }} animationDuration={900} animationEasing="ease-out" />
              ) : (
                <Area key={l.key} dataKey={l.key} type="monotone" stackId={stacked ? "s" : undefined} stroke={l.color} strokeWidth={2} fill={`url(#${id(l.key)})`} activeDot={{ r: 4 }} animationDuration={900} animationEasing="ease-out" />
              ),
            )}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}

// Sparkline — мини-график без осей для карточки показателя.
export function Sparkline({ values, color = "var(--brand)", height = 36 }: { values: number[]; color?: string; height?: number }) {
  if (values.length < 2) return <div style={{ height }} />;
  const max = Math.max(...values, 1e-9);
  const w = 100;
  const pts = values.map((v, i) => [(i / (values.length - 1)) * w, height - 2 - (v / max) * (height - 6)] as const);
  const line = pts.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(2)},${y.toFixed(2)}`).join(" ");
  const gid = "sp" + color.replace(/[^a-z0-9]/gi, "");
  return (
    <svg viewBox={`0 0 ${w} ${height}`} preserveAspectRatio="none" className="block w-full" style={{ height }} aria-hidden>
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.25" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={`${line} L${w},${height} L0,${height} Z`} fill={`url(#${gid})`} />
      <path d={line} fill="none" stroke={color} strokeWidth="1.5" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  );
}
