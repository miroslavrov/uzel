import * as RP from "@radix-ui/react-popover";
import { CalendarDays, ChevronLeft, ChevronRight, X } from "lucide-react";
import { useState } from "react";
import { DayPicker, type DateRange } from "react-day-picker";
import { ru } from "react-day-picker/locale";
import { cn } from "../../lib/utils";
import { Button } from "./button";
import { fieldClass } from "./field";
import { popClass } from "./popover";

export type { DateRange };

const fmt = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", year: "numeric" });

// Даты передаются строкой ГГГГ-ММ-ДД в местном времени: так же, как их принимает шлюз.
export function toISODate(d: Date) {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}
export function fromISODate(s: string): Date | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(s);
  return m ? new Date(+m[1], +m[2] - 1, +m[3]) : undefined;
}

const cell = "size-8 touch:size-10";
const classNames = {
  root: "relative select-none text-13",
  months: "flex flex-col gap-4 sm:flex-row",
  month: "space-y-2",
  month_caption: "flex h-8 items-center justify-center font-medium capitalize",
  nav: "absolute inset-x-0 top-0 flex h-8 items-center justify-between",
  button_previous: "inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-30",
  button_next: "inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-30",
  month_grid: "border-collapse",
  weekday: cn(cell, "text-11 font-normal text-muted-foreground"),
  day: cn(cell, "p-0 text-center"),
  day_button: cn(cell, "inline-flex items-center justify-center rounded-md outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/60"),
  today: "[&>button]:font-semibold [&>button]:text-brand",
  selected: "[&>button]:bg-brand [&>button]:!text-white [&>button]:hover:bg-brand",
  outside: "text-disabled",
  disabled: "pointer-events-none text-disabled opacity-50",
  range_start: "rounded-l-md bg-brand-tint",
  range_end: "rounded-r-md bg-brand-tint",
  range_middle: "bg-brand-tint [&&>button]:!bg-transparent [&&>button]:!text-foreground",
  hidden: "invisible",
};

const components = {
  Chevron: ({ orientation }: { orientation?: "left" | "right" | "up" | "down" }) => (orientation === "left" ? <ChevronLeft className="size-4" /> : <ChevronRight className="size-4" />),
};

// Calendar — календарь одного месяца. Обычно используется внутри DatePicker.
export function Calendar({ value, onChange, min, max }: { value?: Date; onChange: (d: Date | undefined) => void; min?: Date; max?: Date }) {
  return <DayPicker mode="single" locale={ru} weekStartsOn={1} showOutsideDays selected={value} defaultMonth={value} onSelect={onChange} disabled={[...(min ? [{ before: min }] : []), ...(max ? [{ after: max }] : [])]} classNames={classNames} components={components} />;
}

interface TriggerProps {
  text: string;
  empty: boolean;
  clearable: boolean;
  onClear: () => void;
  disabled?: boolean;
  invalid?: boolean;
  className?: string;
  label?: string;
}

function Trigger({ text, empty, clearable, onClear, disabled, invalid, className, label }: TriggerProps) {
  return (
    <div className={cn("relative", className)}>
      <RP.Trigger asChild disabled={disabled}>
        <button type="button" aria-label={label} aria-invalid={invalid || undefined} className={cn(fieldClass, "inline-flex items-center gap-2 pr-8 text-left", empty && "text-disabled")}>
          <CalendarDays className="size-3.5 shrink-0 text-muted-foreground" />
          <span className="truncate">{text}</span>
        </button>
      </RP.Trigger>
      {clearable && !empty && (
        <button type="button" aria-label="Очистить дату" onClick={onClear} className="absolute inset-y-0 right-0 flex w-8 items-center justify-center text-muted-foreground hover:text-foreground">
          <X className="size-3.5" />
        </button>
      )}
    </div>
  );
}

export interface DatePickerProps {
  // value — дата строкой ГГГГ-ММ-ДД или пустая строка.
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  // min и max — границы выбора, тоже ГГГГ-ММ-ДД.
  min?: string;
  max?: string;
  clearable?: boolean;
  disabled?: boolean;
  invalid?: boolean;
  className?: string;
  "aria-label"?: string;
}

// DatePicker — выбор одной даты. Заменяет input type="date".
export function DatePicker({ value, onChange, placeholder = "Выберите дату", min, max, clearable = true, disabled, invalid, className, ...rest }: DatePickerProps) {
  const [open, setOpen] = useState(false);
  const date = fromISODate(value);
  return (
    <RP.Root open={open} onOpenChange={setOpen}>
      <Trigger text={date ? fmt.format(date) : placeholder} empty={!date} clearable={clearable} onClear={() => onChange("")} disabled={disabled} invalid={invalid} className={className} label={rest["aria-label"]} />
      <RP.Portal>
        <RP.Content align="start" sideOffset={4} collisionPadding={8} className={cn(popClass, "p-3")}>
          <Calendar
            value={date}
            min={min ? fromISODate(min) : undefined}
            max={max ? fromISODate(max) : undefined}
            onChange={(d) => {
              onChange(d ? toISODate(d) : "");
              setOpen(false);
            }}
          />
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  );
}

export interface DateRangeValue {
  from: string;
  to: string;
}

const day = 86400000;
const presets: { label: string; days: number }[] = [
  { label: "Сегодня", days: 1 },
  { label: "7 дней", days: 7 },
  { label: "30 дней", days: 30 },
  { label: "90 дней", days: 90 },
];

// DateRangePicker — выбор периода с готовыми вариантами. Значение: { from, to } строками ГГГГ-ММ-ДД.
export function DateRangePicker({ value, onChange, placeholder = "Выберите период", max, disabled, className, ...rest }: { value: DateRangeValue; onChange: (v: DateRangeValue) => void; placeholder?: string; max?: string; disabled?: boolean; className?: string; "aria-label"?: string }) {
  const [open, setOpen] = useState(false);
  const from = fromISODate(value.from);
  const to = fromISODate(value.to);
  const text = from && to ? (value.from === value.to ? fmt.format(from) : `${fmt.format(from)} – ${fmt.format(to)}`) : from ? `${fmt.format(from)} – …` : placeholder;
  const maxDate = max ? fromISODate(max) : undefined;
  return (
    <RP.Root open={open} onOpenChange={setOpen}>
      <Trigger text={text} empty={!from} clearable onClear={() => onChange({ from: "", to: "" })} disabled={disabled} className={className} label={rest["aria-label"]} />
      <RP.Portal>
        <RP.Content align="start" sideOffset={4} collisionPadding={8} className={cn(popClass, "flex max-h-[var(--radix-popover-content-available-height)] flex-col gap-3 overflow-y-auto p-3 sm:flex-row")}>
          <div className="flex gap-1 sm:w-28 sm:flex-col">
            {presets.map((p) => (
              <Button
                key={p.days}
                variant="ghost"
                size="sm"
                className="flex-1 justify-center sm:flex-none sm:justify-start"
                onClick={() => {
                  const end = new Date();
                  onChange({ from: toISODate(new Date(end.getTime() - (p.days - 1) * day)), to: toISODate(end) });
                  setOpen(false);
                }}
              >
                {p.label}
              </Button>
            ))}
          </div>
          <DayPicker
            mode="range"
            locale={ru}
            weekStartsOn={1}
            showOutsideDays
            selected={{ from, to }}
            defaultMonth={from}
            disabled={maxDate ? [{ after: maxDate }] : undefined}
            onSelect={(r) => onChange({ from: r?.from ? toISODate(r.from) : "", to: r?.to ? toISODate(r.to) : "" })}
            classNames={classNames}
            components={components}
          />
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  );
}
