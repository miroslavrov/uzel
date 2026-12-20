// Обёртки кабинета над общей библиотекой components/kit. Выпадающие списки,
// меню, подсказки и переключатели берутся из неё; здесь остаётся только то,
// чего в библиотеке нет: список с несколькими отметками, блок кода, плитка
// показателя, кольцо остатка и подгрузка страниц с сервера по мере прокрутки.
import { Check, ChevronDown, Copy } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Menu as KitMenu, Popover as KitPopover, Select as KitSelect, Spinner, Switch as KitSwitch, Checkbox as KitCheckbox, Tooltip, type MenuEntry, type Option } from "../../components/kit";
import { cn } from "../../lib/utils";

export type { Option };
export { Textarea } from "../../components/kit";

const itemClass =
  "relative flex min-h-8 cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 outline-none transition-colors data-[disabled]:pointer-events-none data-[disabled]:opacity-50 touch:min-h-10";

// Select — выпадающий список библиотеки; label становится подписью для чтения с экрана.
export function Select<T extends string>({ label, ...props }: { value: T | ""; onChange: (v: T) => void; options: Option<T>[]; placeholder?: string; label?: string; className?: string; disabled?: boolean }) {
  return <KitSelect<T> aria-label={label} {...props} />;
}

// MultiSelect — выпадающий список с несколькими отметками.
export function MultiSelect<T extends string>({ value, onChange, options, placeholder, label, empty }: { value: T[]; onChange: (v: T[]) => void; options: Option<T>[]; placeholder: string; label?: string; empty?: string }) {
  const chosen = options.filter((o) => value.includes(o.value));
  return (
    <KitPopover
      className="max-h-[min(320px,var(--radix-popover-content-available-height))] w-[var(--radix-popover-trigger-width)] min-w-[220px] overflow-y-auto p-1 text-13"
      trigger={
        <button
          type="button"
          aria-label={label}
          className="flex min-h-8 w-full min-w-0 items-center justify-between gap-2 rounded-md border border-border bg-background px-2.5 py-1 text-left text-13 outline-none transition-[box-shadow,border-color] hover:border-foreground/20 focus-visible:ring-1 focus-visible:ring-ring touch:min-h-10 touch:text-[16px]"
        >
          {chosen.length === 0 ? (
            <span className="text-disabled">{placeholder}</span>
          ) : (
            <span className="flex min-w-0 flex-wrap gap-1">
              {chosen.map((o) => (
                <span key={o.value} className="inline-flex h-5 items-center rounded-[5px] bg-accent px-1.5 font-mono text-12">
                  {o.label}
                </span>
              ))}
            </span>
          )}
          <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      }
    >
      <div role="listbox" aria-multiselectable aria-label={label}>
        {options.length === 0 && <div className="px-2 py-3 text-center text-muted-foreground">{empty ?? "Нет вариантов"}</div>}
        {options.map((o) => {
          const on = value.includes(o.value);
          return (
            <button
              key={o.value}
              type="button"
              role="option"
              aria-selected={on}
              disabled={o.disabled}
              onClick={() => onChange(on ? value.filter((v) => v !== o.value) : [...value, o.value])}
              className={cn(itemClass, "w-full text-left hover:bg-accent focus-visible:bg-accent disabled:pointer-events-none disabled:opacity-50")}
            >
              <span className={cn("flex size-4 shrink-0 items-center justify-center rounded-[5px] border transition-colors", on ? "border-brand bg-brand text-white" : "border-foreground/25")}>{on && <Check className="size-3" strokeWidth={3} />}</span>
              <span className="min-w-0 flex-1">
                <span className="block truncate">{o.label}</span>
                {o.hint && <span className="block text-12 text-muted-foreground">{o.hint}</span>}
              </span>
            </button>
          );
        })}
      </div>
    </KitPopover>
  );
}

export interface MenuItem {
  label: string;
  icon?: ReactNode;
  onSelect: () => void;
  danger?: boolean;
  disabled?: boolean;
}

// Menu — выпадающее меню действий библиотеки.
export function Menu({ trigger, items, align = "end" }: { trigger: ReactNode; items: (MenuItem | "separator")[]; align?: "start" | "end" }) {
  return <KitMenu trigger={trigger} align={align} className="min-w-[200px]" items={items.map((it): MenuEntry => (it === "separator" ? { separator: true } : it))} />;
}

// Tip — подсказка при наведении и фокусе.
export function Tip({ text, children, side }: { text: ReactNode; children: ReactNode; side?: "top" | "bottom" | "left" | "right" }) {
  return (
    <Tooltip content={text} side={side}>
      {children}
    </Tooltip>
  );
}

// Popover — всплывающая панель с произвольным содержимым.
export function Popover({ align = "end", ...props }: { trigger: ReactNode; children: ReactNode; open?: boolean; onOpenChange?: (v: boolean) => void; align?: "start" | "center" | "end"; className?: string }) {
  return <KitPopover align={align} {...props} />;
}

export function Switch({ label, ...props }: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return <KitSwitch aria-label={label} {...props} />;
}

export function Checkbox({ children, ...props }: { checked: boolean; onChange: (v: boolean) => void; children: ReactNode; disabled?: boolean }) {
  return <KitCheckbox label={children} {...props} />;
}

// Loading — ожидание первой загрузки раздела.
export function Loading() {
  return (
    <div className="flex justify-center py-16">
      <Spinner />
    </div>
  );
}

// CopyIcon — кнопка-значок копирования с подсказкой.
export function CopyIcon({ text, label = "Скопировать" }: { text: string; label?: string }) {
  const [done, setDone] = useState(false);
  return (
    <Tip text={done ? "Скопировано" : label}>
      <button
        type="button"
        aria-label={label}
        onClick={async () => {
          await copyText(text);
          setDone(true);
          setTimeout(() => setDone(false), 1500);
        }}
        className="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 touch:size-9"
      >
        {done ? <Check className="size-3.5 text-success" /> : <Copy className="size-3.5" />}
      </button>
    </Tip>
  );
}

// copyText копирует текст; на странице без HTTPS буфер обмена доступен
// только через выделение.
export async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const el = document.createElement("textarea");
    el.value = text;
    el.style.position = "fixed";
    el.style.opacity = "0";
    document.body.appendChild(el);
    el.select();
    document.execCommand("copy");
    el.remove();
  }
}

// Code — блок кода с кнопкой копирования.
export function Code({ children }: { children: string }) {
  return (
    <div className="group relative rounded-lg border border-border bg-wash">
      <pre className="overflow-x-auto p-3 pr-10 font-mono text-12 leading-5">{children}</pre>
      <div className="absolute right-1 top-1">
        <CopyIcon text={children} />
      </div>
    </div>
  );
}

// Stat — плитка с показателем.
export function Stat({ label, value, hint, icon, tone }: { label: string; value: ReactNode; hint?: ReactNode; icon?: ReactNode; tone?: string }) {
  return (
    <div className="lift rounded-xl border border-border bg-card p-4">
      <div className="flex items-center gap-2 text-12 text-muted-foreground">
        {icon && (
          <span className="flex size-6 items-center justify-center rounded-md bg-accent [&_svg]:size-3.5" style={tone ? { color: tone } : undefined}>
            {icon}
          </span>
        )}
        {label}
      </div>
      <div className="mt-2 text-24 font-medium tabular-nums">{value}</div>
      {hint && <div className="mt-0.5 text-12 text-muted-foreground">{hint}</div>}
    </div>
  );
}

// Ring — круговой показатель доли.
export function Ring({ percent, size = 72, tone }: { percent: number; size?: number; tone: string }) {
  const r = (size - 8) / 2;
  const len = 2 * Math.PI * r;
  const p = Math.max(0, Math.min(100, percent));
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="shrink-0 -rotate-90" role="img" aria-label={`${Math.round(percent)} %`}>
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--accent)" strokeWidth="6" />
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={tone} strokeWidth="6" strokeLinecap="round" strokeDasharray={len} strokeDashoffset={len * (1 - p / 100)} className="transition-[stroke-dashoffset] duration-700 ease-out" />
    </svg>
  );
}

// useInfinite догружает список порциями, когда метка в конце списка попадает в окно.
export function useInfinite<T>(load: (before: string | undefined) => Promise<T[]>, cursor: (item: T) => string, size: number, deps: unknown[]) {
  const [items, setItems] = useState<T[]>([]);
  const [state, setState] = useState<"loading" | "idle" | "end">("loading");
  const [error, setError] = useState("");
  const seq = useRef(0);
  const busy = useRef(false);
  const sentinel = useRef<HTMLDivElement | null>(null);
  const last = useRef<string | undefined>(undefined);

  const more = async (reset: boolean) => {
    if (busy.current && !reset) return;
    busy.current = true;
    const id = reset ? ++seq.current : seq.current;
    if (reset) last.current = undefined;
    setState("loading");
    try {
      const page = await load(last.current);
      if (id !== seq.current) return;
      setItems((old) => (reset ? page : [...old, ...page]));
      if (page.length) last.current = cursor(page[page.length - 1]);
      setState(page.length < size ? "end" : "idle");
      setError("");
    } catch (e) {
      if (id !== seq.current) return;
      setError(e instanceof Error ? e.message : String(e));
      setState("end");
    } finally {
      if (id === seq.current) busy.current = false;
    }
  };

  useEffect(() => {
    setItems([]);
    more(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  useEffect(() => {
    const el = sentinel.current;
    if (!el || state !== "idle") return;
    const io = new IntersectionObserver((entries) => entries[0].isIntersecting && more(false), { rootMargin: "300px" });
    io.observe(el);
    return () => io.disconnect();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state, items.length]);

  return { items, state, error, sentinel, reload: () => more(true), setItems };
}

export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, run, setError };
}
