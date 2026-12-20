import * as RD from "@radix-ui/react-dialog";
import { Check, Copy, Loader2, X } from "lucide-react";
import { Children, forwardRef, isValidElement, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type KeyboardEvent, type ReactNode, type SelectHTMLAttributes } from "react";
import type { Decision } from "../lib/api";
import { decisionShort } from "../lib/labels";
import { cn } from "../lib/utils";
import { Select as KitSelect } from "./kit/select";
import "./kit/kit.css";

type ButtonVariant = "default" | "ghost" | "outline" | "danger" | "danger-outline";

const buttonVariants: Record<ButtonVariant, string> = {
  default: "bg-primary text-primary-foreground hover:opacity-90",
  ghost: "hover:bg-accent",
  outline: "border border-border bg-card shadow-l1 hover:bg-accent",
  danger: "bg-destructive text-white hover:opacity-90",
  "danger-outline": "border border-border bg-transparent text-destructive hover:bg-destructive/10",
};

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: "default" | "icon";
  busy?: boolean;
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(({ className, variant = "default", size = "default", busy, children, disabled, ...props }, ref) => (
  <button
    ref={ref}
    disabled={disabled || busy}
    className={cn(
      "inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-13 font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/60 disabled:pointer-events-none disabled:opacity-50 [&_svg]:size-3.5",
      size === "icon" ? "size-8 touch:size-10" : "h-8 px-3 touch:h-10 touch:px-3.5",
      buttonVariants[variant],
      className,
    )}
    {...props}
  >
    {busy && <Loader2 className="animate-spin" />}
    {children}
  </button>
));
Button.displayName = "Button";

const fieldClass =
  "h-8 w-full min-w-0 rounded-md border border-border bg-background px-2.5 text-13 outline-none placeholder:text-disabled focus-visible:ring-1 focus-visible:ring-ring disabled:opacity-50 touch:h-10 touch:text-[16px]";

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(({ className, ...props }, ref) => (
  <input ref={ref} className={cn(fieldClass, className)} {...props} />
));
Input.displayName = "Input";

// Select сохраняет прежний вид вызова (<option> внутри, onChange с e.target.value),
// но рисует библиотечный список из kit, а не системный элемент браузера.
// В новом коде используйте Select из components/kit.
export function Select({ className, children, value, onChange, disabled, ...props }: Pick<SelectHTMLAttributes<HTMLSelectElement>, "className" | "children" | "disabled" | "aria-label" | "required"> & { value?: string; onChange?: (e: { target: { value: string } }) => void }) {
  const options: { value: string; label: ReactNode; disabled?: boolean }[] = [];
  const collect = (nodes: ReactNode) =>
    Children.forEach(nodes, (c) => {
      if (!isValidElement<{ value?: string; children?: ReactNode; disabled?: boolean }>(c)) return;
      if (c.type === "option") options.push({ value: String(c.props.value ?? c.props.children ?? ""), label: c.props.children, disabled: c.props.disabled });
      else collect(c.props.children);
    });
  collect(children);
  return <KitSelect className={className} value={value ?? ""} onChange={(v) => onChange?.({ target: { value: v } })} options={options} disabled={disabled} aria-label={props["aria-label"]} />;
}

export function Field({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="block space-y-1.5">
      <span className="text-13 font-medium">{label}</span>
      {children}
      {hint && <span className="block text-12 text-muted-foreground">{hint}</span>}
    </label>
  );
}

export function Card({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("rounded-xl border border-border bg-card", className)}>{children}</div>;
}

export function Page({ title, description, actions, children, wide }: { title: string; description?: ReactNode; actions?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <div className={cn("mx-auto w-full px-4 pb-20 pt-5 md:px-6 md:pt-7", wide ? "max-w-[1120px]" : "max-w-[800px]")}>
      <div className="mb-6 flex flex-col gap-3 sm:flex-row sm:items-start">
        <div className="min-w-0 flex-1">
          <h1 className="text-18 font-medium">{title}</h1>
          {description && <p className="mt-0.5 max-w-[640px] text-14 text-muted-foreground">{description}</p>}
        </div>
        {actions && <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>}
      </div>
      <div className="space-y-8">{children}</div>
    </div>
  );
}

export function Section({ title, description, actions, children }: { title?: string; description?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section>
      {(title || actions) && (
        <div className="mb-3 flex flex-wrap items-end gap-3">
          <div className="min-w-0 flex-1">
            {title && <h2 className="text-14 font-medium">{title}</h2>}
            {description && <p className="mt-0.5 text-13 text-muted-foreground">{description}</p>}
          </div>
          {actions}
        </div>
      )}
      {children}
    </section>
  );
}

export function Row({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex flex-col gap-2.5 px-4 py-3.5 sm:flex-row sm:items-center sm:gap-4">
      <div className="min-w-0 flex-1">
        <div className="text-14">{label}</div>
        {hint && <div className="mt-0.5 text-13 text-muted-foreground">{hint}</div>}
      </div>
      {children && <div className="flex min-w-0 shrink-0 flex-wrap items-center gap-2">{children}</div>}
    </div>
  );
}

type Tone = "muted" | "green" | "orange" | "red" | "blue" | "purple";
const tones: Record<Tone, string> = {
  muted: "bg-muted text-muted-foreground",
  green: "bg-local/12 text-local",
  orange: "bg-waiting/12 text-waiting",
  red: "bg-block/12 text-block",
  blue: "bg-external/12 text-external",
  purple: "bg-mask/12 text-mask",
};

export function Pill({ children, tone = "muted", className }: { children: ReactNode; tone?: Tone; className?: string }) {
  return <span className={cn("inline-flex h-5 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-1.5 text-11 font-medium", tones[tone], className)}>{children}</span>;
}

const decisionTone: Record<Decision, Tone> = { external: "blue", mask: "purple", local: "green", block: "red" };

export function DecisionPill({ decision }: { decision: Decision | "" }) {
  if (!decision) return <Pill>Не проверялся</Pill>;
  return (
    <Pill tone={decisionTone[decision]}>
      <span className="size-1.5 rounded-full bg-current" />
      {decisionShort[decision]}
    </Pill>
  );
}

export function Tabs<T extends string>({ value, onChange, items, className }: { value: T; onChange: (v: T) => void; items: { value: T; label: string }[]; className?: string }) {
  return (
    <div role="tablist" className={cn("no-scrollbar flex gap-1 overflow-x-auto", className)}>
      {items.map((i) => (
        <button
          key={i.value}
          role="tab"
          aria-selected={value === i.value}
          onClick={() => onChange(i.value)}
          className={cn("inline-flex h-8 shrink-0 items-center rounded-lg px-2.5 text-13 touch:h-10 touch:px-3", value === i.value ? "bg-accent font-medium text-foreground" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground")}
        >
          {i.label}
        </button>
      ))}
    </div>
  );
}

// Segmented — выбор одного значения из нескольких коротких.
export function Segmented<T extends string>({ value, onChange, items, label }: { value: T; onChange: (v: T) => void; items: { value: T; label: string; dot?: string }[]; label: string }) {
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex max-w-full flex-wrap gap-0.5 rounded-lg bg-muted p-0.5">
      {items.map((i) => (
        <button
          key={i.value}
          type="button"
          role="radio"
          aria-checked={value === i.value}
          onClick={() => onChange(i.value)}
          className={cn("inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-13 touch:h-9", value === i.value ? "bg-card font-medium text-foreground shadow-l1" : "text-muted-foreground hover:text-foreground")}
        >
          {i.dot && <span className="size-1.5 rounded-full" style={{ background: i.dot }} />}
          {i.label}
        </button>
      ))}
    </div>
  );
}

export function Empty({ icon, title, hint, action }: { icon: ReactNode; title: string; hint?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center px-6 py-12 text-center">
      <div className="mb-3 text-muted-foreground [&_svg]:size-5">{icon}</div>
      <div className="text-14 font-medium">{title}</div>
      {hint && <p className="mt-1 max-w-sm text-13 text-muted-foreground">{hint}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn("size-4 animate-spin text-muted-foreground", className)} />;
}

export function Loading() {
  return (
    <div className="flex justify-center py-16">
      <Spinner />
    </div>
  );
}

export function ErrorNote({ children }: { children: ReactNode }) {
  if (!children) return null;
  return (
    <div role="alert" className="rounded-lg bg-block/10 px-3 py-2 text-13 text-block">
      {children}
    </div>
  );
}

// Dialog: окно по центру на широком экране и лист снизу на телефоне.
export function Dialog({ open, onOpenChange, title, description, children, wide }: { open: boolean; onOpenChange: (v: boolean) => void; title: string; description?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <RD.Root open={open} onOpenChange={onOpenChange}>
      <RD.Portal>
        <RD.Overlay className="fade-in fixed inset-0 z-40 bg-black/40" />
        <RD.Content
          className={cn(
            "fixed z-50 flex max-h-[92dvh] flex-col bg-card shadow-l4 outline-none",
            "max-sm:sheet-in max-sm:inset-x-0 max-sm:bottom-0 max-sm:rounded-t-2xl max-sm:pb-[env(safe-area-inset-bottom)]",
            "sm:dialog-pop sm:left-1/2 sm:top-1/2 sm:w-[calc(100vw-2rem)] sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-xl sm:border sm:border-border",
            wide ? "sm:max-w-[640px]" : "sm:max-w-[460px]",
          )}
        >
          <div className="flex items-start gap-3 px-5 pb-1 pt-4">
            <div className="min-w-0 flex-1">
              <RD.Title className="text-14 font-medium">{title}</RD.Title>
              {description ? <RD.Description className="mt-1 text-13 text-muted-foreground">{description}</RD.Description> : <RD.Description className="sr-only">{title}</RD.Description>}
            </div>
            <RD.Close asChild>
              <Button variant="ghost" size="icon" aria-label="Закрыть" className="-mr-2 -mt-1 text-muted-foreground">
                <X />
              </Button>
            </RD.Close>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5 pt-3">{children}</div>
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  );
}

export function Confirm({ open, onOpenChange, title, body, confirm, onConfirm }: { open: boolean; onOpenChange: (v: boolean) => void; title: string; body: ReactNode; confirm: string; onConfirm: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title}>
      <div className="text-13 text-muted-foreground">{body}</div>
      <div className="mt-3">
        <ErrorNote>{error}</ErrorNote>
      </div>
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="outline" onClick={() => onOpenChange(false)}>
          Отмена
        </Button>
        <Button
          variant="danger"
          busy={busy}
          onClick={async () => {
            setBusy(true);
            setError("");
            try {
              await onConfirm();
              onOpenChange(false);
            } catch (e) {
              setError(e instanceof Error ? e.message : String(e));
            } finally {
              setBusy(false);
            }
          }}
        >
          {confirm}
        </Button>
      </div>
    </Dialog>
  );
}

export function CopyButton({ text, label = "Скопировать" }: { text: string; label?: string }) {
  const [done, setDone] = useState(false);
  return (
    <Button
      variant="outline"
      onClick={async () => {
        await navigator.clipboard.writeText(text);
        setDone(true);
        setTimeout(() => setDone(false), 1500);
      }}
    >
      {done ? <Check /> : <Copy />}
      {done ? "Скопировано" : label}
    </Button>
  );
}

// TagInput — список коротких значений: ввод через Enter или запятую.
export function TagInput({ value, onChange, placeholder, mono }: { value: string[]; onChange: (v: string[]) => void; placeholder: string; mono?: boolean }) {
  const [draft, setDraft] = useState("");
  const commit = () => {
    const parts = draft.split(/[,\n]/).map((s) => s.trim()).filter(Boolean);
    if (parts.length) onChange([...value, ...parts.filter((p) => !value.includes(p))]);
    setDraft("");
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      commit();
    } else if (e.key === "Backspace" && !draft && value.length) {
      onChange(value.slice(0, -1));
    }
  };
  return (
    <div className="flex min-h-8 w-full flex-wrap items-center gap-1 rounded-md border border-border bg-background p-1 focus-within:ring-1 focus-within:ring-ring">
      {value.map((v) => (
        <span key={v} className={cn("inline-flex h-6 max-w-full items-center gap-1 rounded-[5px] bg-accent pl-1.5 pr-0.5 text-12", mono && "font-mono")}>
          <span className="truncate">{v}</span>
          <button type="button" aria-label={`Убрать ${v}`} onClick={() => onChange(value.filter((x) => x !== v))} className="inline-flex size-5 items-center justify-center rounded text-muted-foreground hover:bg-tint hover:text-foreground disabled:hidden">
            <X className="size-3" />
          </button>
        </span>
      ))}
      <input
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={onKey}
        onBlur={commit}
        placeholder={value.length ? "" : placeholder}
        aria-label={placeholder}
        className={cn("h-6 min-w-[120px] flex-1 bg-transparent px-1.5 text-13 outline-none placeholder:text-disabled touch:text-[16px]", mono && "font-mono")}
      />
    </div>
  );
}

export function Meter({ value, max, tone }: { value: number; max: number; tone?: string }) {
  const p = max > 0 ? Math.min(100, (value / max) * 100) : 0;
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-accent" role="progressbar" aria-valuenow={Math.round(p)} aria-valuemin={0} aria-valuemax={100}>
      <div className="h-full rounded-full transition-[width] duration-500" style={{ width: `${p}%`, background: tone ?? "var(--brand)" }} />
    </div>
  );
}
