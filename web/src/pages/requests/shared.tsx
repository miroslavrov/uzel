import { Check, CircleDot, Clock, X } from "lucide-react";
import type { ReactNode } from "react";
import { Dialog, ErrorNote, Pill } from "../../components/kit";
import { Loading } from "../cabinet/ui";
import { cabinet, type Claim, type ClaimKind, type ClaimStatus, type ClaimStep } from "../../lib/api";
import { useData } from "../../lib/useData";
import { cn, fmtDate, fmtDateTime, plural, rub } from "../../lib/utils";

export const kindLabel: Record<ClaimKind, string> = {
  key: "Новый ключ",
  model: "Доступ к модели",
  rpm: "Повышение предела запросов",
  budget: "Повышение бюджета",
};

export const statusLabel: Record<ClaimStatus, string> = {
  pending: "Ждёт решения",
  approved: "Одобрена",
  rejected: "Отклонена",
  cancelled: "Отозвана",
  expired: "Срок истёк",
};
const statusTone: Record<ClaimStatus, "orange" | "green" | "red" | "muted"> = { pending: "orange", approved: "green", rejected: "red", cancelled: "muted", expired: "muted" };

export function StatusPill({ status }: { status: ClaimStatus }) {
  return <Pill tone={statusTone[status]}>{statusLabel[status]}</Pill>;
}

// Суть заявки одной строкой.
export function claimText(c: Claim): string {
  const p = c.params;
  switch (c.kind) {
    case "key":
      return `Ключ «${p.name}» для ${(p.models ?? []).join(", ")}${p.rpm ? `, ${p.rpm} запросов в минуту` : ""}${p.days ? `, на ${p.days} ${plural(p.days, "день", "дня", "дней")}` : ""}`;
    case "model":
      return `Модель ${p.model}`;
    case "rpm":
      return `До ${p.rpm} запросов в минуту на ключ`;
    case "budget":
      return `Личный бюджет ${rub(p.limit ?? 0)} в месяц`;
  }
}

// Сколько осталось до конца срока рассмотрения.
export function deadline(c: Claim): string {
  const days = Math.ceil((new Date(c.expires_at).getTime() - Date.now()) / 864e5);
  if (days <= 0) return "срок истекает сегодня";
  return `на рассмотрение ${plural(days, "остался", "осталось", "осталось")} ${days} ${plural(days, "день", "дня", "дней")}`;
}

const stepLabel: Record<ClaimStep["action"], string> = {
  created: "Заявка подана",
  approved: "Одобрена",
  rejected: "Отклонена",
  cancelled: "Отозвана автором",
  expired: "Срок рассмотрения истёк",
  applied: "Изменение применено",
  failed: "Изменение применить не удалось",
};
const stepIcon: Record<ClaimStep["action"], { icon: typeof Check; tone: string }> = {
  created: { icon: CircleDot, tone: "text-brand bg-brand-tint" },
  approved: { icon: Check, tone: "text-local bg-local/12" },
  applied: { icon: Check, tone: "text-local bg-local/12" },
  rejected: { icon: X, tone: "text-block bg-block/12" },
  failed: { icon: X, tone: "text-block bg-block/12" },
  cancelled: { icon: X, tone: "text-muted-foreground bg-accent" },
  expired: { icon: Clock, tone: "text-muted-foreground bg-accent" },
};

// ClaimDialog — заявка целиком: суть, обоснование и перечень шагов.
export function ClaimDialog({ id, onClose, footer }: { id: string | null; onClose: () => void; footer?: (c: Claim) => ReactNode }) {
  return (
    <Dialog wide open={!!id} onOpenChange={(v) => !v && onClose()} title="Заявка">
      {id && <ClaimBody id={id} footer={footer} />}
    </Dialog>
  );
}

function ClaimBody({ id, footer }: { id: string; footer?: (c: Claim) => ReactNode }) {
  const d = useData(() => cabinet.claim(id), [id]);
  if (!d.data) return d.error ? <ErrorNote>{d.error}</ErrorNote> : <Loading />;
  const { claim: c, steps } = d.data;
  return (
    <div className="space-y-5">
      <div>
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-14 font-medium">{kindLabel[c.kind]}</span>
          <StatusPill status={c.status} />
        </div>
        <p className="mt-1 text-13">{claimText(c)}</p>
        <p className="mt-1 text-12 text-muted-foreground">
          {c.login}
          {c.team && ` · команда ${c.team}`} · подана {fmtDate(c.created_at)}
          {c.status === "pending" && ` · ${deadline(c)}`}
        </p>
      </div>
      <div>
        <div className="mb-1 text-12 text-muted-foreground">Обоснование</div>
        <p className="whitespace-pre-wrap break-words rounded-lg bg-wash px-3 py-2 text-13">{c.reason}</p>
      </div>
      {c.result && (
        <div>
          <div className="mb-1 text-12 text-muted-foreground">Что изменилось</div>
          <p className="text-13">{c.result}</p>
        </div>
      )}
      <div>
        <div className="mb-2 text-12 text-muted-foreground">Ход рассмотрения</div>
        <ol className="space-y-3">
          {steps.map((s, i) => {
            const st = stepIcon[s.action] ?? stepIcon.created;
            return (
              <li key={s.id} className="relative flex gap-3">
                {i < steps.length - 1 && <span className="absolute left-3 top-6 h-[calc(100%-12px)] w-px bg-border" />}
                <span className={cn("flex size-6 shrink-0 items-center justify-center rounded-full", st.tone)}>
                  <st.icon className="size-3.5" />
                </span>
                <div className="min-w-0 flex-1 pt-0.5">
                  <div className="text-13">
                    {stepLabel[s.action] ?? s.action}
                    <span className="text-muted-foreground"> · {s.actor}</span>
                  </div>
                  {s.comment && <p className="mt-0.5 whitespace-pre-wrap break-words text-13 text-muted-foreground">{s.comment}</p>}
                  <div className="mt-0.5 text-12 text-muted-foreground">{fmtDateTime(s.time)}</div>
                </div>
              </li>
            );
          })}
        </ol>
      </div>
      {footer?.(c)}
    </div>
  );
}

// ClaimRow — строка списка заявок.
export function ClaimRow({ c, onOpen, who, children }: { c: Claim; onOpen: () => void; who?: boolean; children?: ReactNode }) {
  return (
    <div className="flex flex-col gap-3 px-4 py-3.5 transition-colors hover:bg-accent/40 sm:flex-row sm:items-center">
      <button type="button" onClick={onOpen} className="min-w-0 flex-1 rounded-md text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/60">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-14 font-medium">{kindLabel[c.kind]}</span>
          <StatusPill status={c.status} />
        </div>
        <div className="mt-1 break-words text-13">{claimText(c)}</div>
        <div className="mt-1 text-12 text-muted-foreground">
          {who && (
            <>
              {c.login}
              {c.team && ` · ${c.team}`} ·{" "}
            </>
          )}
          {fmtDate(c.created_at)}
          {c.status === "pending" ? ` · ${deadline(c)}` : c.decided_by ? ` · решение: ${c.decided_by}` : ""}
        </div>
      </button>
      {children && <div className="flex shrink-0 gap-2">{children}</div>}
    </div>
  );
}
