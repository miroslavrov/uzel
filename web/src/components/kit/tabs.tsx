import * as RT from "@radix-ui/react-tabs";
import { motion } from "motion/react";
import { useId, type ReactNode } from "react";
import { cn } from "../../lib/utils";

export interface TabItem<T extends string = string> {
  value: T;
  label: ReactNode;
  icon?: ReactNode;
  // content — содержимое вкладки. Можно не задавать и показывать его самостоятельно по value.
  content?: ReactNode;
}

// Tabs — вкладки с подвижной подложкой под выбранной.
export function Tabs<T extends string = string>({ value, onChange, items, className, listClassName }: { value: T; onChange: (v: T) => void; items: TabItem<T>[]; className?: string; listClassName?: string }) {
  const id = useId();
  return (
    <RT.Root value={value} onValueChange={(v) => onChange(v as T)} className={className}>
      <RT.List className={cn("no-scrollbar inline-flex max-w-full gap-0.5 overflow-x-auto rounded-lg bg-muted p-0.5", listClassName)}>
        {items.map((i) => (
          <RT.Trigger key={i.value} value={i.value} className="relative inline-flex h-7 shrink-0 items-center rounded-md px-2.5 text-13 text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 data-[state=active]:font-medium data-[state=active]:text-foreground touch:h-9 touch:px-3">
            {value === i.value && <motion.span layoutId={id} className="absolute inset-0 rounded-md bg-card shadow-l1" transition={{ duration: 0.2, ease: [0.23, 1, 0.32, 1] }} />}
            <span className="relative inline-flex items-center gap-1.5">
              {i.icon}
              {i.label}
            </span>
          </RT.Trigger>
        ))}
      </RT.List>
      {items.map((i) => i.content !== undefined && <RT.Content key={i.value} value={i.value} className="mt-3 outline-none">{i.content}</RT.Content>)}
    </RT.Root>
  );
}

// Segmented — выбор одного значения из нескольких коротких (то же, что Tabs, но без содержимого).
export function Segmented<T extends string>({ value, onChange, items, label }: { value: T; onChange: (v: T) => void; items: { value: T; label: string; dot?: string }[]; label: string }) {
  const id = useId();
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex max-w-full flex-wrap gap-0.5 rounded-lg bg-muted p-0.5">
      {items.map((i) => (
        <button
          key={i.value}
          type="button"
          role="radio"
          aria-checked={value === i.value}
          onClick={() => onChange(i.value)}
          className={cn("relative inline-flex h-7 items-center rounded-md px-2.5 text-13 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/60 touch:h-9", value === i.value ? "font-medium text-foreground" : "text-muted-foreground hover:text-foreground")}
        >
          {value === i.value && <motion.span layoutId={id} className="absolute inset-0 rounded-md bg-card shadow-l1" transition={{ duration: 0.2, ease: [0.23, 1, 0.32, 1] }} />}
          <span className="relative inline-flex items-center gap-1.5">
            {i.dot && <span className="size-1.5 rounded-full" style={{ background: i.dot }} />}
            {i.label}
          </span>
        </button>
      ))}
    </div>
  );
}
