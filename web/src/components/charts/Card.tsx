import type { CSSProperties, ReactNode } from "react";
import { cn } from "../../lib/utils";
import "./charts.css";

// ChartCard — карточка графика: заголовок, пояснение, действия и содержимое.
// index задаёт очерёдность появления карточек на странице.
export function ChartCard({ title, hint, actions, children, className, index = 0, flush }: { title?: ReactNode; hint?: ReactNode; actions?: ReactNode; children: ReactNode; className?: string; index?: number; flush?: boolean }) {
  return (
    <section className={cn("chart-rise flex min-w-0 flex-col rounded-xl border border-border bg-card", className)} style={{ "--i": index } as CSSProperties}>
      {(title || actions) && (
        <header className="flex flex-wrap items-start gap-x-3 gap-y-2 px-4 pt-3.5">
          <div className="min-w-[9rem] flex-1">
            <h2 className="text-14 font-medium">{title}</h2>
            {hint && <p className="mt-0.5 text-12 text-muted-foreground">{hint}</p>}
          </div>
          {actions && <div className="flex shrink-0 flex-wrap items-center gap-1.5">{actions}</div>}
        </header>
      )}
      <div className={cn("min-h-0 flex-1", !flush && "p-4")}>{children}</div>
    </section>
  );
}

export function ChartEmpty({ height = 220, children = "За этот период данных нет" }: { height?: number; children?: ReactNode }) {
  return (
    <div className="flex items-center justify-center text-13 text-muted-foreground" style={{ height }}>
      {children}
    </div>
  );
}

// Legend — легенда с отключением рядов: нажатие скрывает ряд, повторное возвращает.
export function Legend({ items, hidden, onToggle, className }: { items: { key: string; label: string; color: string; value?: string; dashed?: boolean }[]; hidden?: Set<string>; onToggle?: (key: string) => void; className?: string }) {
  return (
    <div className={cn("flex flex-wrap gap-x-1 gap-y-1", className)}>
      {items.map((i) => {
        const off = hidden?.has(i.key);
        return (
          <button
            key={i.key}
            type="button"
            disabled={!onToggle}
            aria-pressed={!off}
            title={onToggle ? (off ? "Показать ряд" : "Скрыть ряд") : undefined}
            onClick={() => onToggle?.(i.key)}
            className={cn("inline-flex h-6 max-w-full items-center gap-1.5 rounded-md px-1.5 text-12 transition-opacity enabled:hover:bg-accent", off ? "text-disabled line-through opacity-60" : "text-muted-foreground")}
          >
            <span className={cn("h-2 shrink-0 rounded-sm", i.dashed ? "w-3 border-t-2 border-dashed bg-transparent" : "w-2")} style={i.dashed ? { borderColor: i.color } : { background: off ? "var(--disabled)" : i.color }} />
            <span className="truncate">{i.label}</span>
            {i.value && <span className="tabular-nums text-foreground">{i.value}</span>}
          </button>
        );
      })}
    </div>
  );
}

// TooltipBox — подсказка графика: заголовок и строки «ряд — значение».
export function TooltipBox({ title, rows, footer }: { title: ReactNode; rows: { label: string; value: string; color?: string; dashed?: boolean }[]; footer?: ReactNode }) {
  return (
    <div className="wax min-w-[160px] max-w-[280px] rounded-lg px-3 py-2 text-12">
      <div className="mb-1.5 font-medium">{title}</div>
      <div className="space-y-1">
        {rows.map((r) => (
          <div key={r.label} className="flex items-center gap-2">
            {r.color && <span className={cn("h-2 w-2 shrink-0 rounded-sm", r.dashed && "opacity-50")} style={{ background: r.color }} />}
            <span className="min-w-0 flex-1 truncate text-muted-foreground">{r.label}</span>
            <span className="tabular-nums">{r.value}</span>
          </div>
        ))}
      </div>
      {footer && <div className="mt-1.5 border-t border-border pt-1.5 text-11 text-muted-foreground">{footer}</div>}
    </div>
  );
}
