import { useCallback, useMemo } from "react";
import { useSearchParams } from "react-router-dom";
import type { Step } from "./api";

// Период хранится в адресной строке: range — готовый отрезок («7d»), либо
// from и to — границы в формате ISO. Так ссылкой на график можно поделиться.

export const presets = [
  { value: "24h", label: "24 часа", hours: 24 },
  { value: "7d", label: "7 дней", hours: 7 * 24 },
  { value: "30d", label: "30 дней", hours: 30 * 24 },
  { value: "90d", label: "90 дней", hours: 90 * 24 },
  { value: "365d", label: "Год", hours: 365 * 24 },
] as const;

export type PresetValue = (typeof presets)[number]["value"];

export interface Period {
  from: Date;
  to: Date;
  preset: PresetValue | "";
}

const HOUR = 3600_000;
export const DAY = 24 * HOUR;

// Конец готового отрезка — начало следующего часа: адрес запроса не меняется
// каждую секунду, и ответ можно держать в памяти.
function presetPeriod(value: PresetValue): Period {
  const p = presets.find((x) => x.value === value)!;
  const to = new Date(Math.ceil(Date.now() / HOUR) * HOUR);
  let from = new Date(to.getTime() - p.hours * HOUR);
  if (p.hours > 24) {
    // Отрезок в днях начинается с начала суток.
    from = new Date(from.getFullYear(), from.getMonth(), from.getDate() + 1);
  }
  return { from, to, preset: value };
}

export function parsePeriod(params: URLSearchParams, fallback: PresetValue = "30d"): Period {
  const from = new Date(params.get("from") ?? "");
  const to = new Date(params.get("to") ?? "");
  if (!isNaN(from.getTime()) && !isNaN(to.getTime()) && from < to) return { from, to, preset: "" };
  const range = params.get("range");
  return presetPeriod(presets.some((p) => p.value === range) ? (range as PresetValue) : fallback);
}

export function usePeriod(fallback: PresetValue = "30d") {
  const [params, setParams] = useSearchParams();
  const key = `${params.get("range")}|${params.get("from")}|${params.get("to")}`;
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const period = useMemo(() => parsePeriod(params, fallback), [key, fallback]);
  const setPeriod = useCallback(
    (next: { preset: PresetValue } | { from: Date; to: Date }) => {
      setParams(
        (prev) => {
          const p = new URLSearchParams(prev);
          p.delete("range");
          p.delete("from");
          p.delete("to");
          if ("preset" in next) {
            if (next.preset !== fallback) p.set("range", next.preset);
          } else {
            p.set("from", next.from.toISOString());
            p.set("to", next.to.toISOString());
          }
          return p;
        },
        { replace: true },
      );
    },
    [setParams, fallback],
  );
  return { period, setPeriod };
}

// Шаг графика по длине периода.
export function stepFor(p: Period): Step {
  const days = (p.to.getTime() - p.from.getTime()) / DAY;
  if (days <= 3) return "hour";
  if (days <= 120) return "day";
  return "week";
}

export const stepMs: Record<Step, number> = { hour: HOUR, day: DAY, week: 7 * DAY };

export const range = (p: Period) => ({ from: p.from.toISOString(), to: p.to.toISOString() });

const dm = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short" });
const dmy = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", year: "numeric" });
const dmUTC = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", timeZone: "UTC" });
const dmyUTC = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
const wdUTC = new Intl.DateTimeFormat("ru-RU", { weekday: "short", timeZone: "UTC" });
const hm = new Intl.DateTimeFormat("ru-RU", { hour: "2-digit", minute: "2-digit" });
const full = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

export function periodLabel(p: Period) {
  if (p.preset) return presets.find((x) => x.value === p.preset)!.label;
  // Конец периода не включается: показываем последний вошедший день.
  const last = new Date(p.to.getTime() - 1);
  const sameYear = p.from.getFullYear() === last.getFullYear();
  return `${(sameYear ? dm : dmy).format(p.from)} — ${dmy.format(last)}`;
}

// Подписи отрезков. Сутки и недели шлюз считает по UTC, поэтому и подписываются по UTC.
export function tickLabel(iso: string, step: Step | "") {
  const d = new Date(iso);
  return step === "hour" ? hm.format(d) : dmUTC.format(d);
}

export function bucketLabel(iso: string, step: Step | "") {
  const d = new Date(iso);
  if (step === "hour") return full.format(d);
  if (step === "week") return `${dmUTC.format(d)} — ${dmyUTC.format(new Date(d.getTime() + 6 * DAY))}`;
  return `${wdUTC.format(d)}, ${dmyUTC.format(d)}`;
}
