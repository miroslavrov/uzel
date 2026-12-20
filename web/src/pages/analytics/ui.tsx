// Обёртки над Radix UI и react-day-picker для разделов аналитики, журнала и
// оповещений. Временные: после слияния общей библиотеки components/kit их
// заменят её компоненты.
import * as RD from "@radix-ui/react-dialog";
import * as RM from "@radix-ui/react-dropdown-menu";
import * as RP from "@radix-ui/react-popover";
import * as RS from "@radix-ui/react-select";
import * as RW from "@radix-ui/react-switch";
import * as RT from "@radix-ui/react-tooltip";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ArrowDownRight, ArrowUpRight, CalendarDays, Check, ChevronDown, Minus, X } from "lucide-react";
import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { DayPicker, type DateRange } from "react-day-picker";
import { ru } from "react-day-picker/locale";
import "react-day-picker/style.css";
import "../../components/charts/charts.css";
import { Button } from "../../components/ui";
import { cn } from "../../lib/utils";
import { DAY, periodLabel, presets, type Period, type PresetValue } from "./period";

const client = new QueryClient({
  defaultOptions: { queries: { staleTime: 30_000, refetchOnWindowFocus: false, retry: 1 } },
});

// QueryBoundary даёт страницам общий запас загруженных данных и подсказки.
export function QueryBoundary({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={client}>
      <RT.Provider delayDuration={250}>{children}</RT.Provider>
    </QueryClientProvider>
  );
}

const pop = "wax pop-in z-50 rounded-xl p-1 text-13 outline-none";
const item =
  "relative flex h-8 cursor-default select-none items-center gap-2 rounded-lg pl-2 pr-7 outline-none data-[highlighted]:bg-accent data-[disabled]:opacity-50 touch:h-10";

export interface Option {
  value: string;
  label: string;
  hint?: string;
  dot?: string;
}

const ALL = "__all__";

// Select — выпадающий список. Пустое значение означает «любое» и показывается подписью all.
export function Select({ value, onChange, options, all, label, className, disabled }: { value: string; onChange: (v: string) => void; options: Option[]; all?: string; label: string; className?: string; disabled?: boolean }) {
  // Значение, которого нет в списке (пришло из адресной строки), остаётся выбранным.
  const list = value && !options.some((o) => o.value === value) ? [{ value, label: value }, ...options] : options;
  return (
    <RS.Root value={value || (all ? ALL : undefined)} onValueChange={(v) => onChange(v === ALL ? "" : v)} disabled={disabled}>
      <RS.Trigger
        aria-label={label}
        className={cn(
          "inline-flex h-8 min-w-0 items-center justify-between gap-1.5 rounded-md border border-border bg-card px-2.5 text-13 shadow-l1 outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/60 data-[placeholder]:text-muted-foreground disabled:opacity-50 touch:h-10",
          value && all && "border-brand/40 bg-brand-tint",
          className,
        )}
      >
        <span className="truncate">
          <RS.Value placeholder={label} />
        </span>
        <RS.Icon>
          <ChevronDown className="size-3.5 text-muted-foreground" />
        </RS.Icon>
      </RS.Trigger>
      <RS.Portal>
        <RS.Content position="popper" sideOffset={4} className={cn(pop, "max-h-[min(360px,var(--radix-select-content-available-height))] min-w-[max(180px,var(--radix-select-trigger-width))] overflow-hidden")}>
          <RS.Viewport>
            {all && (
              <RS.Item value={ALL} className={cn(item, "text-muted-foreground")}>
                <RS.ItemText>{all}</RS.ItemText>
                <RS.ItemIndicator className="absolute right-2">
                  <Check className="size-3.5" />
                </RS.ItemIndicator>
              </RS.Item>
            )}
            {list.map((o) => (
              <RS.Item key={o.value} value={o.value} className={item}>
                {o.dot && <span className="size-2 shrink-0 rounded-full" style={{ background: o.dot }} />}
                <RS.ItemText>{o.label}</RS.ItemText>
                {o.hint && <span className="ml-auto pl-3 text-12 text-muted-foreground">{o.hint}</span>}
                <RS.ItemIndicator className="absolute right-2">
                  <Check className="size-3.5" />
                </RS.ItemIndicator>
              </RS.Item>
            ))}
          </RS.Viewport>
        </RS.Content>
      </RS.Portal>
    </RS.Root>
  );
}

export function Popover({ trigger, children, align = "start", className, open, onOpenChange }: { trigger: ReactNode; children: ReactNode; align?: "start" | "center" | "end"; className?: string; open?: boolean; onOpenChange?: (v: boolean) => void }) {
  return (
    <RP.Root open={open} onOpenChange={onOpenChange}>
      <RP.Trigger asChild>{trigger}</RP.Trigger>
      <RP.Portal>
        <RP.Content align={align} sideOffset={6} collisionPadding={8} className={cn(pop, "p-3", className)}>
          {children}
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  );
}

export function Menu({ trigger, items, align = "end" }: { trigger: ReactNode; items: { label: string; icon?: ReactNode; onSelect: () => void; danger?: boolean; disabled?: boolean }[]; align?: "start" | "end" }) {
  return (
    <RM.Root>
      <RM.Trigger asChild>{trigger}</RM.Trigger>
      <RM.Portal>
        <RM.Content align={align} sideOffset={4} className={cn(pop, "min-w-[190px]")}>
          {items.map((i) => (
            <RM.Item key={i.label} disabled={i.disabled} onSelect={i.onSelect} className={cn(item, "pr-3 [&_svg]:size-3.5 [&_svg]:text-muted-foreground", i.danger && "text-destructive [&_svg]:text-destructive")}>
              {i.icon}
              {i.label}
            </RM.Item>
          ))}
        </RM.Content>
      </RM.Portal>
    </RM.Root>
  );
}

export function Hint({ text, children }: { text: ReactNode; children: ReactNode }) {
  return (
    <RT.Root>
      <RT.Trigger asChild>{children}</RT.Trigger>
      <RT.Portal>
        <RT.Content sideOffset={6} collisionPadding={8} className="wax pop-in z-[60] max-w-[280px] rounded-lg px-2.5 py-1.5 text-12">
          {text}
        </RT.Content>
      </RT.Portal>
    </RT.Root>
  );
}

export function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <RW.Root
      checked={checked}
      onCheckedChange={onChange}
      disabled={disabled}
      aria-label={label}
      className="relative h-5 w-9 shrink-0 rounded-full bg-tint outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/60 data-[state=checked]:bg-brand disabled:opacity-50"
    >
      <RW.Thumb className="block size-4 translate-x-0.5 rounded-full bg-white shadow-l1 transition-transform duration-200 data-[state=checked]:translate-x-[18px]" />
    </RW.Root>
  );
}

// Sheet — боковая карточка: справа на широком экране, лист снизу на телефоне.
export function Sheet({ open, onOpenChange, title, description, children, wide }: { open: boolean; onOpenChange: (v: boolean) => void; title: ReactNode; description?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <RD.Root open={open} onOpenChange={onOpenChange}>
      <RD.Portal>
        <RD.Overlay className="fade-in fixed inset-0 z-40 bg-black/40" />
        <RD.Content
          className={cn(
            "fixed z-50 flex flex-col bg-card shadow-l4 outline-none",
            "max-sm:sheet-in max-sm:inset-x-0 max-sm:bottom-0 max-sm:max-h-[90dvh] max-sm:rounded-t-2xl max-sm:pb-[env(safe-area-inset-bottom)]",
            "sm:side-in sm:inset-y-0 sm:right-0 sm:w-full sm:border-l sm:border-border",
            wide ? "sm:max-w-[620px]" : "sm:max-w-[460px]",
          )}
        >
          <div className="flex items-start gap-3 border-b border-border px-5 py-3.5">
            <div className="min-w-0 flex-1">
              <RD.Title className="truncate text-14 font-medium">{title}</RD.Title>
              {description ? <RD.Description className="mt-0.5 truncate text-12 text-muted-foreground">{description}</RD.Description> : <RD.Description className="sr-only">Подробности</RD.Description>}
            </div>
            <RD.Close asChild>
              <Button variant="ghost" size="icon" aria-label="Закрыть" className="-mr-2 -mt-1 text-muted-foreground">
                <X />
              </Button>
            </RD.Close>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  );
}

// PeriodPicker — выбор периода: готовые отрезки и произвольный диапазон в календаре.
export function PeriodPicker({ period, onChange, max = 400 }: { period: Period; onChange: (next: { preset: PresetValue } | { from: Date; to: Date }) => void; max?: number }) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<DateRange | undefined>();
  const [narrow, setNarrow] = useState(() => window.innerWidth < 640);
  useEffect(() => {
    if (!open) return;
    setNarrow(window.innerWidth < 640);
    // Конец периода не включается, поэтому в календаре отмечается предыдущий день.
    setDraft({ from: period.from, to: new Date(period.to.getTime() - 1) });
  }, [open, period]);
  const today = new Date();
  const tooLong = draft?.from && draft.to && (draft.to.getTime() - draft.from.getTime()) / DAY > max;
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      align="end"
      className="p-0"
      trigger={
        <Button variant="outline" className="font-normal" aria-label="Период">
          <CalendarDays className="text-muted-foreground" />
          {periodLabel(period)}
          <ChevronDown className="text-muted-foreground" />
        </Button>
      }
    >
      <div className="flex flex-col sm:flex-row">
        <div className="no-scrollbar flex gap-0.5 overflow-x-auto border-border p-2 max-sm:border-b sm:w-[132px] sm:flex-col sm:border-r">
          {presets.map((p) => (
            <button
              key={p.value}
              type="button"
              onClick={() => {
                onChange({ preset: p.value });
                setOpen(false);
              }}
              className={cn("flex h-8 shrink-0 items-center rounded-lg px-2.5 text-13 touch:h-10", period.preset === p.value ? "bg-accent font-medium" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground")}
            >
              {p.label}
            </button>
          ))}
        </div>
        <div className="p-2">
          <DayPicker
            mode="range"
            locale={ru}
            weekStartsOn={1}
            numberOfMonths={narrow ? 1 : 2}
            defaultMonth={new Date(today.getFullYear(), today.getMonth() - (narrow ? 0 : 1))}
            selected={draft}
            onSelect={setDraft}
            disabled={{ after: today }}
            endMonth={today}
          />
          <div className="flex items-center gap-2 border-t border-border px-1 pt-2">
            <span className={cn("mr-auto text-12", tooLong ? "text-block" : "text-muted-foreground")}>
              {tooLong ? `Не больше ${max} дней` : draft?.from && draft.to ? periodLabel({ from: draft.from, to: new Date(draft.to.getTime() + 1), preset: "" }) : "Выберите первый и последний день"}
            </span>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              Отмена
            </Button>
            <Button
              disabled={!draft?.from || !draft.to || !!tooLong}
              onClick={() => {
                const f = draft!.from!;
                const t = draft!.to!;
                onChange({ from: new Date(f.getFullYear(), f.getMonth(), f.getDate()), to: new Date(t.getFullYear(), t.getMonth(), t.getDate() + 1) });
                setOpen(false);
              }}
            >
              Применить
            </Button>
          </div>
        </div>
      </div>
    </Popover>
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

export function Skeleton({ className, style }: { className?: string; style?: CSSProperties }) {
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
