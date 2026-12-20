import * as RC from "@radix-ui/react-checkbox";
import * as RSw from "@radix-ui/react-switch";
import { Check } from "lucide-react";
import { useId, type ReactNode } from "react";
import { cn } from "../../lib/utils";

interface ToggleProps {
  checked: boolean;
  onChange: (v: boolean) => void;
  // label и hint — подпись справа и пояснение под ней. Без label задайте aria-label.
  label?: ReactNode;
  hint?: ReactNode;
  disabled?: boolean;
  className?: string;
  "aria-label"?: string;
}

function Labelled({ id, label, hint, disabled, className, children }: { id: string; label?: ReactNode; hint?: ReactNode; disabled?: boolean; className?: string; children: ReactNode }) {
  if (!label) return <>{children}</>;
  return (
    <div className={cn("flex items-start gap-2.5", disabled && "opacity-60", className)}>
      {children}
      <label htmlFor={id} className="min-w-0 flex-1 select-none">
        <span className="block text-13">{label}</span>
        {hint && <span className="mt-0.5 block text-12 text-muted-foreground">{hint}</span>}
      </label>
    </div>
  );
}

// Switch — переключатель «включено / выключено».
export function Switch({ checked, onChange, label, hint, disabled, className, ...rest }: ToggleProps) {
  const id = useId();
  return (
    <Labelled id={id} label={label} hint={hint} disabled={disabled} className={className}>
      <RSw.Root
        id={id}
        checked={checked}
        onCheckedChange={onChange}
        disabled={disabled}
        aria-label={rest["aria-label"]}
        className="relative mt-px inline-flex h-[18px] w-8 shrink-0 items-center rounded-full bg-tint outline-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-ring/60 disabled:opacity-50 data-[state=checked]:bg-brand"
      >
        <RSw.Thumb className="block size-3.5 translate-x-0.5 rounded-full bg-white shadow-l1 transition-transform duration-200 data-[state=checked]:translate-x-4" />
      </RSw.Root>
    </Labelled>
  );
}

// Checkbox — флажок.
export function Checkbox({ checked, onChange, label, hint, disabled, className, ...rest }: ToggleProps) {
  const id = useId();
  return (
    <Labelled id={id} label={label} hint={hint} disabled={disabled} className={className}>
      <RC.Root
        id={id}
        checked={checked}
        onCheckedChange={(v) => onChange(v === true)}
        disabled={disabled}
        aria-label={rest["aria-label"]}
        className="mt-px inline-flex size-4 shrink-0 items-center justify-center rounded-[5px] border border-foreground/25 bg-background outline-none transition-colors duration-150 hover:border-foreground/40 focus-visible:ring-2 focus-visible:ring-ring/60 disabled:opacity-50 data-[state=checked]:border-brand data-[state=checked]:bg-brand"
      >
        <RC.Indicator>
          <Check className="size-3 text-white" strokeWidth={3} />
        </RC.Indicator>
      </RC.Root>
    </Labelled>
  );
}
