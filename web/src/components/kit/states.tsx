import { Loader2 } from "lucide-react";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";

// Skeleton — серая заготовка на месте ещё не загруженного содержимого. Размер задаётся классами.
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn("kit-skeleton h-4 rounded-md", className)} />;
}

// SkeletonRows — заготовка списка из нескольких строк.
export function SkeletonRows({ rows = 5, className }: { rows?: number; className?: string }) {
  return (
    <div role="status" aria-label="Загрузка" className={cn("divide-y divide-border", className)}>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex items-center gap-3 px-4 py-3.5">
          <Skeleton className="size-8 shrink-0 rounded-lg" />
          <div className="flex-1 space-y-2">
            <Skeleton className="h-3.5" />
            <Skeleton className="h-3 w-1/3" />
          </div>
          <Skeleton className="h-6 w-16" />
        </div>
      ))}
    </div>
  );
}

// SkeletonCards — заготовка сетки карточек с показателями.
export function SkeletonCards({ count = 4, className }: { count?: number; className?: string }) {
  return (
    <div role="status" aria-label="Загрузка" className={cn("grid grid-cols-2 gap-3 lg:grid-cols-4", className)}>
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="space-y-3 rounded-xl border border-border bg-card p-4">
          <Skeleton className="h-3 w-1/2" />
          <Skeleton className="h-6 w-2/3" />
        </div>
      ))}
    </div>
  );
}

// EmptyState — пустое состояние раздела: значок, заголовок, пояснение и действие.
export function EmptyState({ icon, title, hint, action, className }: { icon: ReactNode; title: string; hint?: ReactNode; action?: ReactNode; className?: string }) {
  return (
    <div className={cn("flex flex-col items-center px-6 py-12 text-center", className)}>
      <div className="mb-3 flex size-10 items-center justify-center rounded-xl bg-accent text-muted-foreground [&_svg]:size-5">{icon}</div>
      <div className="text-14 font-medium">{title}</div>
      {hint && <p className="mt-1 max-w-sm text-13 text-muted-foreground">{hint}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn("size-4 animate-spin text-muted-foreground", className)} />;
}

// ErrorNote — сообщение об ошибке внутри формы или раздела. Пустое содержимое не показывается.
export function ErrorNote({ children, className }: { children: ReactNode; className?: string }) {
  if (!children) return null;
  return (
    <div role="alert" className={cn("rounded-lg bg-block/10 px-3 py-2 text-13 text-block", className)}>
      {children}
    </div>
  );
}
