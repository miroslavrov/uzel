import * as RS from "@radix-ui/react-select";
import { Check, ChevronDown } from "lucide-react";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";
import { fieldClass } from "./field";

export interface Option<T extends string = string> {
  value: T;
  label: ReactNode;
  // hint — вторая строка пояснения под названием.
  hint?: ReactNode;
  // dot — цвет точки слева (например, цвет решения шлюза).
  dot?: string;
  disabled?: boolean;
}

export interface SelectProps<T extends string = string> {
  value: T | "";
  onChange: (value: T) => void;
  options: Option<T>[];
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  className?: string;
  "aria-label"?: string;
}

// Radix не допускает пустую строку как значение пункта; пункт «не выбрано» получает служебное значение.
const EMPTY = "\u0000empty";
const enc = (v: string) => (v === "" ? EMPTY : v);
const dec = (v: string) => (v === EMPTY ? "" : v);

// Select — выпадающий список. Пункт со значением "" разрешён (например, «Все»).
export function Select<T extends string = string>({ value, onChange, options, placeholder = "Выберите", disabled, invalid, className, ...rest }: SelectProps<T>) {
  const hasEmpty = options.some((o) => o.value === "");
  return (
    <RS.Root value={value === "" && !hasEmpty ? "" : enc(value)} onValueChange={(v) => onChange(dec(v) as T)} disabled={disabled}>
      <RS.Trigger aria-label={rest["aria-label"]} aria-invalid={invalid || undefined} className={cn(fieldClass, "inline-flex items-center justify-between gap-2 text-left data-[placeholder]:text-disabled [&>span]:truncate", className)}>
        <RS.Value placeholder={placeholder} />
        <RS.Icon>
          <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
        </RS.Icon>
      </RS.Trigger>
      <RS.Portal>
        <RS.Content position="popper" sideOffset={4} className="kit-pop wax z-[60] max-h-[min(var(--radix-select-content-available-height),320px)] min-w-[var(--radix-select-trigger-width)] overflow-hidden rounded-lg">
          <RS.Viewport className="p-1">
            {options.map((o) => (
              <RS.Item
                key={o.value}
                value={enc(o.value)}
                disabled={o.disabled}
                className="relative flex cursor-default select-none items-start gap-2 rounded-md py-1.5 pl-2 pr-8 text-13 outline-none data-[disabled]:opacity-50 data-[highlighted]:bg-accent touch:py-2.5 touch:text-14"
              >
                {o.dot && <span className="mt-[7px] size-1.5 shrink-0 rounded-full" style={{ background: o.dot }} />}
                <span className="min-w-0">
                  <RS.ItemText>{o.label}</RS.ItemText>
                  {o.hint && <span className="block text-12 text-muted-foreground">{o.hint}</span>}
                </span>
                <RS.ItemIndicator className="absolute right-2 top-1/2 -translate-y-1/2">
                  <Check className="size-3.5 text-brand" />
                </RS.ItemIndicator>
              </RS.Item>
            ))}
          </RS.Viewport>
        </RS.Content>
      </RS.Portal>
    </RS.Root>
  );
}
