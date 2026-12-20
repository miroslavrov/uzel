import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

const int = new Intl.NumberFormat("ru-RU");
const compact = new Intl.NumberFormat("ru-RU", { notation: "compact", maximumFractionDigits: 1 });

export const num = (v: number) => int.format(v);
export const short = (v: number) => (v < 10000 ? int.format(v) : compact.format(v));

// Рубли: мелкие суммы показываются с копейками и долями копеек, крупные — без.
export function rub(v: number) {
  const digits = v === 0 ? 0 : v < 1 ? 4 : v < 1000 ? 2 : 0;
  return new Intl.NumberFormat("ru-RU", { minimumFractionDigits: digits, maximumFractionDigits: digits }).format(v) + " ₽";
}

export function percent(part: number, total: number) {
  if (!total) return "0%";
  const p = (part / total) * 100;
  return (p > 0 && p < 1 ? "<1" : Math.round(p)) + "%";
}

const dateTime = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit" });
const dateOnly = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", year: "numeric" });
const dayMonth = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", timeZone: "UTC" });

export const fmtDateTime = (iso: string) => dateTime.format(new Date(iso));
export const fmtDate = (iso: string) => dateOnly.format(new Date(iso));
export const fmtDay = (date: string) => dayMonth.format(new Date(date + "T00:00:00Z"));

export function duration(ms: number) {
  return ms < 1000 ? `${ms} мс` : `${(ms / 1000).toFixed(1).replace(".", ",")} с`;
}

// Склонение: plural(3, "запрос", "запроса", "запросов").
export function plural(n: number, one: string, few: string, many: string) {
  const a = Math.abs(n) % 100;
  const b = a % 10;
  if (a > 10 && a < 20) return many;
  if (b > 1 && b < 5) return few;
  if (b === 1) return one;
  return many;
}
