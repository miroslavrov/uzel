import * as RP from "@radix-ui/react-popover";
import { Command } from "cmdk";
import { wordFilter } from "./command";
import { Check, ChevronsUpDown, Plus } from "lucide-react";
import { useState, type ReactNode } from "react";
import { cn } from "../../lib/utils";
import { fieldClass } from "./field";
import { popClass } from "./popover";

export interface ComboboxOption {
  value: string;
  label?: string;
  hint?: ReactNode;
}

export interface ComboboxProps {
  value: string;
  onChange: (value: string) => void;
  options: ComboboxOption[];
  placeholder?: string;
  searchPlaceholder?: string;
  emptyText?: string;
  // allowCustom разрешает ввести значение, которого нет в списке.
  allowCustom?: boolean;
  disabled?: boolean;
  invalid?: boolean;
  className?: string;
  "aria-label"?: string;
}

// Combobox — выбор из списка с поиском по мере ввода.
export function Combobox({ value, onChange, options, placeholder = "Выберите", searchPlaceholder = "Поиск…", emptyText = "Ничего не найдено", allowCustom, disabled, invalid, className, ...rest }: ComboboxProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const current = options.find((o) => o.value === value);
  const q = query.trim();
  const custom = allowCustom && q && !options.some((o) => o.value === q || o.label === q);
  const pick = (v: string) => {
    onChange(v);
    setOpen(false);
    setQuery("");
  };
  return (
    <RP.Root open={open} onOpenChange={setOpen}>
      <RP.Trigger asChild disabled={disabled}>
        <button type="button" role="combobox" aria-expanded={open} aria-label={rest["aria-label"]} aria-invalid={invalid || undefined} className={cn(fieldClass, "inline-flex items-center justify-between gap-2 text-left", !value && "text-disabled", className)}>
          <span className="truncate">{current?.label ?? (value || placeholder)}</span>
          <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </RP.Trigger>
      <RP.Portal>
        <RP.Content align="start" sideOffset={4} collisionPadding={8} className={cn(popClass, "w-[var(--radix-popover-trigger-width)] min-w-[220px] overflow-hidden")}>
          <Command loop filter={wordFilter}>
            <Command.Input value={query} onValueChange={setQuery} placeholder={searchPlaceholder} className="h-9 w-full border-b border-border bg-transparent px-3 text-13 outline-none placeholder:text-disabled touch:h-11 touch:text-[16px]" />
            <Command.List className="max-h-[240px] overflow-y-auto p-1">
              {!custom && <Command.Empty className="px-2 py-4 text-center text-13 text-muted-foreground">{emptyText}</Command.Empty>}
              {options.map((o) => (
                <Command.Item key={o.value} value={`${o.label ?? ""} ${o.value}`} onSelect={() => pick(o.value)} className="flex cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 text-13 outline-none data-[selected=true]:bg-accent touch:py-2.5 touch:text-14">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate">{o.label ?? o.value}</span>
                    {o.hint && <span className="block truncate text-12 text-muted-foreground">{o.hint}</span>}
                  </span>
                  {o.value === value && <Check className="size-3.5 shrink-0 text-brand" />}
                </Command.Item>
              ))}
              {custom && (
                <Command.Item value={q} forceMount onSelect={() => pick(q)} className="flex cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 text-13 outline-none data-[selected=true]:bg-accent touch:py-2.5">
                  <Plus className="size-3.5 text-muted-foreground" />
                  <span className="truncate">Использовать «{q}»</span>
                </Command.Item>
              )}
            </Command.List>
          </Command>
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  );
}
