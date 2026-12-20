import { Check, Inbox, X } from "lucide-react";
import { useState } from "react";
import { Button, Card, Dialog, EmptyState as Empty, ErrorNote, Field, Page, Tabs } from "../../components/kit";
import { Loading } from "../cabinet/ui";
import { cabinet, type Claim, type ClaimStatus } from "../../lib/api";
import { useSession } from "../../lib/session";
import { useData } from "../../lib/useData";
import "../cabinet/cabinet.css";
import { Select, Textarea, useAction } from "../cabinet/ui";
import { ClaimDialog, ClaimRow, claimText, kindLabel } from "./shared";

type Filter = "pending" | "all";
const statuses: { value: ClaimStatus | "any"; label: string }[] = [
  { value: "any", label: "Все рассмотренные" },
  { value: "approved", label: "Одобренные" },
  { value: "rejected", label: "Отклонённые" },
  { value: "cancelled", label: "Отозванные" },
  { value: "expired", label: "С истёкшим сроком" },
];

// Queue — очередь заявок на одобрение. Руководитель видит заявки своей
// команды, администратор — все: отбор делает шлюз.
export function ClaimQueue() {
  const { user } = useSession();
  const [filter, setFilter] = useState<Filter>("pending");
  const [status, setStatus] = useState<ClaimStatus | "any">("any");
  const claims = useData(() => cabinet.claims(filter === "pending" ? "pending" : ""), [filter]);
  const [open, setOpen] = useState<string | null>(null);
  const [deciding, setDeciding] = useState<{ claim: Claim; approve: boolean } | null>(null);

  const shown = (claims.data ?? []).filter((c) => (filter === "pending" ? true : c.status !== "pending" && (status === "any" || c.status === status)));

  return (
    <Page
      title="Заявки сотрудников"
      description={user.role === "lead" ? `Заявки сотрудников команды «${user.team}». Одобренное изменение шлюз применяет сразу: выпускает ключ, открывает модель, меняет предел или бюджет.` : "Заявки сотрудников всех команд. Одобренное изменение шлюз применяет сразу: выпускает ключ, открывает модель, меняет предел или бюджет."}
    >
      <ErrorNote>{claims.error}</ErrorNote>
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Tabs
            value={filter}
            onChange={setFilter}
            items={[
              { value: "pending", label: "Ждут решения" },
              { value: "all", label: "Рассмотренные" },
            ]}
            className="flex-1"
          />
          {filter === "all" && <Select label="Статус" className="w-56" value={status} onChange={setStatus} options={statuses} />}
        </div>
        <Card className="overflow-hidden">
          {!claims.data ? (
            !claims.error && <Loading />
          ) : shown.length === 0 ? (
            <Empty icon={<Inbox />} title={filter === "pending" ? "Очередь пуста" : "Заявок нет"} hint={filter === "pending" ? "Новые заявки появятся здесь, а в центре уведомлений придёт сообщение." : undefined} />
          ) : (
            <div className="divide-y divide-border">
              {shown.map((c) => (
                <ClaimRow key={c.id} c={c} who onOpen={() => setOpen(c.id)}>
                  {c.status === "pending" && (
                    <>
                      <Button variant="outline" onClick={() => setDeciding({ claim: c, approve: false })}>
                        <X /> Отклонить
                      </Button>
                      <Button onClick={() => setDeciding({ claim: c, approve: true })}>
                        <Check /> Одобрить
                      </Button>
                    </>
                  )}
                </ClaimRow>
              ))}
            </div>
          )}
        </Card>
      </div>

      <ClaimDialog
        id={open}
        onClose={() => setOpen(null)}
        footer={(c) =>
          c.status === "pending" && (
            <div className="flex justify-end gap-2 border-t border-border pt-4">
              <Button
                variant="outline"
                onClick={() => {
                  setOpen(null);
                  setDeciding({ claim: c, approve: false });
                }}
              >
                Отклонить
              </Button>
              <Button
                onClick={() => {
                  setOpen(null);
                  setDeciding({ claim: c, approve: true });
                }}
              >
                Одобрить
              </Button>
            </div>
          )
        }
      />
      <Dialog open={!!deciding} onOpenChange={(v) => !v && setDeciding(null)} title={deciding?.approve ? "Одобрить заявку" : "Отклонить заявку"}>
        {deciding && (
          <Decide
            claim={deciding.claim}
            approve={deciding.approve}
            onCancel={() => setDeciding(null)}
            onDone={() => {
              setDeciding(null);
              claims.reload();
            }}
          />
        )}
      </Dialog>
    </Page>
  );
}

function Decide({ claim, approve, onCancel, onDone }: { claim: Claim; approve: boolean; onCancel: () => void; onDone: () => void }) {
  const [comment, setComment] = useState("");
  const act = useAction();
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        act.run(async () => {
          await cabinet.decideClaim(claim.id, approve, comment.trim());
          onDone();
        });
      }}
    >
      <div className="rounded-lg bg-wash px-3 py-2 text-13">
        <div className="font-medium">
          {kindLabel[claim.kind]} · {claim.login}
        </div>
        <div className="mt-0.5 break-words text-muted-foreground">{claimText(claim)}</div>
      </div>
      <Field label={approve ? "Комментарий (необязательно)" : "Причина отказа"} hint={approve ? "После одобрения изменение применится сразу, сотрудник получит уведомление." : "Сотрудник увидит причину в уведомлении и в заявке."}>
        <Textarea autoFocus required={!approve} maxLength={1000} value={comment} onChange={(e) => setComment(e.target.value)} />
      </Field>
      <ErrorNote>{act.error}</ErrorNote>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onCancel}>
          Отмена
        </Button>
        <Button type="submit" variant={approve ? "default" : "danger"} busy={act.busy} disabled={!approve && !comment.trim()}>
          {approve ? "Одобрить" : "Отклонить"}
        </Button>
      </div>
    </form>
  );
}
