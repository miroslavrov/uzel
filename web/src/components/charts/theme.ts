import type { DataClass, Decision } from "../../lib/api";
import { num, rub, short } from "../../lib/utils";

// Цвета рядов. Решения шлюза и классы данных сохраняют свои цвета на всех экранах.
export const palette = ["var(--external)", "var(--mask)", "var(--local)", "var(--waiting)", "#e5559f", "#14b8c4", "#c2a000", "#7c8799", "#5e6ad2", "#b0703c"];
export const otherColor = "var(--disabled)";

export const decisionColor: Record<Decision, string> = { external: "var(--external)", mask: "var(--mask)", local: "var(--local)", block: "var(--block)" };
export const classColor: Record<DataClass, string> = { secret: "var(--block)", personal: "var(--mask)", internal: "var(--waiting)", document: "var(--local)" };

export const colorAt = (i: number) => palette[i % palette.length];

export const fmt = {
  count: (v: number) => num(Math.round(v)),
  short: (v: number) => short(Math.round(v)),
  rub: (v: number) => rub(v),
  // Оси: короткая запись без копеек.
  rubAxis: (v: number) => (v >= 1000 ? short(Math.round(v)) : String(Math.round(v * 100) / 100).replace(".", ",")) + " ₽",
  ms: (v: number) => (v < 1000 ? `${Math.round(v)} мс` : `${(v / 1000).toFixed(v < 10000 ? 2 : 1).replace(".", ",")} с`),
  pct: (v: number) => {
    const p = v * 100;
    return (p !== 0 && Math.abs(p) < 10 ? p.toFixed(1).replace(".", ",") : String(Math.round(p))) + "%";
  },
};

export type Format = (v: number) => string;
