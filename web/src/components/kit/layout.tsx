import { motion } from "motion/react";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";
import { ease } from "./motion";

// Card — поверхность для содержимого. hover добавляет приподнимание при наведении.
export function Card({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("rounded-xl border border-border bg-card shadow-l1", className)}>{children}</div>;
}

// Page — каркас страницы панели: заголовок, пояснение, действия справа.
export function Page({ title, description, actions, children, wide }: { title: string; description?: ReactNode; actions?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <div className={cn("mx-auto w-full px-4 pb-20 pt-5 md:px-6 md:pt-7", wide ? "max-w-[1120px]" : "max-w-[840px]")}>
      <div className="mb-6 flex flex-col gap-3 sm:flex-row sm:items-start">
        <div className="min-w-0 flex-1">
          <h1 className="text-18 font-semibold tracking-tight">{title}</h1>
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

// Row — строка настройки: подпись и пояснение слева, элемент управления справа.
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

// List и ListItem — список строк внутри Card: строки появляются по очереди и подсвечиваются при наведении.
export function List({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <motion.div className={cn("divide-y divide-border", className)} initial="hidden" animate="shown" variants={{ hidden: {}, shown: { transition: { staggerChildren: 0.03 } } }}>
      {children}
    </motion.div>
  );
}

export function ListItem({ children, className, onClick }: { children: ReactNode; className?: string; onClick?: () => void }) {
  return (
    <motion.div
      variants={{ hidden: { opacity: 0, y: 6 }, shown: { opacity: 1, y: 0, transition: { duration: 0.24, ease } } }}
      onClick={onClick}
      className={cn("transition-colors first:rounded-t-xl last:rounded-b-xl hover:bg-accent/40", onClick && "cursor-pointer", className)}
    >
      {children}
    </motion.div>
  );
}

export type Tone = "muted" | "green" | "orange" | "red" | "blue" | "purple";
const tones: Record<Tone, string> = {
  muted: "bg-muted text-muted-foreground",
  green: "bg-local/12 text-local",
  orange: "bg-waiting/12 text-waiting",
  red: "bg-block/12 text-block",
  blue: "bg-external/12 text-external",
  purple: "bg-mask/12 text-mask",
};

// Pill — короткая цветная метка состояния.
export function Pill({ children, tone = "muted", className, dot }: { children: ReactNode; tone?: Tone; className?: string; dot?: boolean }) {
  return (
    <span className={cn("inline-flex h-5 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-1.5 text-11 font-medium", tones[tone], className)}>
      {dot && <span className="size-1.5 rounded-full bg-current" />}
      {children}
    </span>
  );
}

// Meter — полоса заполнения (расход бюджета). Заполняется с анимацией.
export function Meter({ value, max, tone }: { value: number; max: number; tone?: string }) {
  const p = max > 0 ? Math.min(100, (value / max) * 100) : 0;
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-accent" role="progressbar" aria-valuenow={Math.round(p)} aria-valuemin={0} aria-valuemax={100}>
      <motion.div className="h-full rounded-full" initial={{ width: 0 }} animate={{ width: `${p}%` }} transition={{ duration: 0.7, ease }} style={{ background: tone ?? "var(--brand)" }} />
    </div>
  );
}

// Kbd — обозначение клавиши.
export function Kbd({ children }: { children: ReactNode }) {
  return <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded border border-border bg-muted px-1 font-sans text-11 text-muted-foreground">{children}</kbd>;
}
