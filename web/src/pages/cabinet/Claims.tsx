import { Boxes, Gauge, Inbox, KeyRound, Plus, Wallet } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { Button, Card, ConfirmDialog as Confirm, Dialog, EmptyState as Empty, ErrorNote, Field, Input, Page, Tabs } from "../../components/kit";
import { Loading } from "./ui";
import { cabinet, type Claim, type ClaimKind, type ClaimParams } from "../../lib/api";
import { useData } from "../../lib/useData";
import { cn } from "../../lib/utils";
import { ClaimDialog, ClaimRow, kindLabel } from "../requests/shared";
import "./cabinet.css";
import { MultiSelect, Select, Textarea, useAction } from "./ui";

const kinds: { kind: ClaimKind; icon: typeof KeyRound; hint: string }[] = [
  { kind: "key", icon: KeyRound, hint: "Ключ сверх вашего предела или с моделями, которые вам ещё не разрешены" },
  { kind: "model", icon: Boxes, hint: "Модель добавится в список разрешённых вам" },
  { kind: "rpm", icon: Gauge, hint: "Больше запросов в минуту на ключ" },
  { kind: "budget", icon: Wallet, hint: "Личный месячный бюджет на внешние модели" },
];

type Filter = "pending" | "done";

export function CabinetClaims() {
  const claims = useData(cabinet.myClaims, []);
  const [params, setParams] = useSearchParams();
  const [filter, setFilter] = useState<Filter>("pending");
  const [creating, setCreating] = useState<ClaimKind | "pick" | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const [cancelling, setCancelling] = useState<Claim | null>(null);

  // Ссылка вида ?new=model сразу открывает форму заявки.
  useEffect(() => {
    const k = params.get("new");
    if (k) {
      setCreating(kinds.some((x) => x.kind === k) ? (k as ClaimKind) : "pick");
      setParams({}, { replace: true });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const pending = claims.data?.filter((c) => c.status === "pending") ?? [];
  const done = claims.data?.filter((c) => c.status !== "pending") ?? [];
  const shown = filter === "pending" ? pending : done;

  return (
    <Page
      title="Заявки"
      description="Попросите новый ключ, доступ к модели, больший предел или бюджет. Заявку рассматривает руководитель вашей команды или администратор; одобренное изменение применяется сразу."
      actions={
        <Button onClick={() => setCreating("pick")}>
          <Plus /> Новая заявка
        </Button>
      }
    >
      <ErrorNote>{claims.error}</ErrorNote>
      <div className="space-y-3">
        <Tabs
          value={filter}
          onChange={setFilter}
          items={[
            { value: "pending", label: `Ждут решения${pending.length ? ` · ${pending.length}` : ""}` },
            { value: "done", label: `Рассмотренные${done.length ? ` · ${done.length}` : ""}` },
          ]}
        />
        <Card className="overflow-hidden">
          {!claims.data ? (
            !claims.error && <Loading />
          ) : shown.length === 0 ? (
            <Empty
              icon={<Inbox />}
              title={filter === "pending" ? "Заявок на рассмотрении нет" : "Рассмотренных заявок нет"}
              hint={filter === "pending" ? "Если вам не хватает модели, ключа или бюджета — подайте заявку." : undefined}
              action={filter === "pending" ? <Button onClick={() => setCreating("pick")}>Новая заявка</Button> : undefined}
            />
          ) : (
            <div className="divide-y divide-border">
              {shown.map((c) => (
                <ClaimRow key={c.id} c={c} onOpen={() => setOpen(c.id)}>
                  {c.status === "pending" && (
                    <Button variant="outline" onClick={() => setCancelling(c)}>
                      Отозвать
                    </Button>
                  )}
                </ClaimRow>
              ))}
            </div>
          )}
        </Card>
      </div>

      <Dialog open={!!creating} onOpenChange={(v) => !v && setCreating(null)} title={creating && creating !== "pick" ? kindLabel[creating] : "Новая заявка"} description={creating === "pick" ? "Что нужно?" : undefined}>
        {creating === "pick" && (
          <div className="stagger space-y-2">
            {kinds.map((k) => (
              <button
                key={k.kind}
                type="button"
                onClick={() => setCreating(k.kind)}
                className="lift flex w-full items-center gap-3 rounded-lg border border-border bg-card p-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
              >
                <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-brand-tint text-brand">
                  <k.icon className="size-4" />
                </span>
                <span className="min-w-0">
                  <span className="block text-13 font-medium">{kindLabel[k.kind]}</span>
                  <span className="block text-12 text-muted-foreground">{k.hint}</span>
                </span>
              </button>
            ))}
          </div>
        )}
        {creating && creating !== "pick" && (
          <ClaimForm
            kind={creating}
            onBack={() => setCreating("pick")}
            onDone={() => {
              setCreating(null);
              setFilter("pending");
              claims.reload();
            }}
          />
        )}
      </Dialog>

      <ClaimDialog id={open} onClose={() => setOpen(null)} />
      <Confirm
        open={!!cancelling}
        onOpenChange={(v) => !v && setCancelling(null)}
        title="Отозвать заявку?"
        body="Заявка уйдёт из очереди руководителя. При необходимости её можно подать заново."
        confirm="Отозвать"
        onConfirm={async () => {
          await cabinet.cancelClaim(cancelling!.id);
          await claims.reload();
        }}
      />
    </Page>
  );
}

const terms = [
  { value: "30", label: "30 дней" },
  { value: "90", label: "90 дней" },
  { value: "180", label: "180 дней" },
  { value: "365", label: "1 год" },
];

function ClaimForm({ kind, onBack, onDone }: { kind: ClaimKind; onBack: () => void; onDone: () => void }) {
  const models = useData(cabinet.models, []);
  const [name, setName] = useState("");
  const [chosen, setChosen] = useState<string[]>([]);
  const [model, setModel] = useState("");
  const [rpm, setRpm] = useState("");
  const [days, setDays] = useState("90");
  const [limit, setLimit] = useState("");
  const [reason, setReason] = useState("");
  const act = useAction();

  if (!models.data) return models.error ? <ErrorNote>{models.error}</ErrorNote> : <Loading />;
  const all = models.data.models;
  const closed = all.filter((m) => !m.allowed);
  const zone = (z: string) => (z === "local" ? "локальная зона" : "внешняя зона");

  const params: ClaimParams | null =
    kind === "key"
      ? name.trim() && chosen.length
        ? { name: name.trim(), models: chosen, rpm: Number(rpm) || 0, days: Number(days) }
        : null
      : kind === "model"
        ? model
          ? { model }
          : null
        : kind === "rpm"
          ? Number(rpm) > 0
            ? { rpm: Number(rpm) }
            : null
          : Number(limit) > 0
            ? { limit: Number(limit) }
            : null;
  const left = 10 - [...reason.trim()].length;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!params) return;
    act.run(async () => {
      await cabinet.createClaim(kind, params, reason.trim());
      onDone();
    });
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      {kind === "key" && (
        <>
          <Field label="Название ключа">
            <Input autoFocus required maxLength={64} value={name} onChange={(e) => setName(e.target.value)} placeholder="Например, «Агент сборки»" />
          </Field>
          <Field label="Модели">
            <MultiSelect label="Модели" value={chosen} onChange={setChosen} placeholder="Выберите модели" options={all.map((m) => ({ value: m.id, label: m.id, hint: `${zone(m.zone)}${m.allowed ? "" : " · сейчас не разрешена"}` }))} />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="Запросов в минуту" hint="Пусто — без предела.">
              <Input inputMode="numeric" value={rpm} onChange={(e) => setRpm(e.target.value.replace(/\D/g, ""))} />
            </Field>
            <Field label="Срок действия">
              <Select label="Срок действия" value={days} onChange={setDays} options={terms} />
            </Field>
          </div>
        </>
      )}
      {kind === "model" &&
        (closed.length === 0 ? (
          <p className="rounded-lg bg-wash px-3 py-2 text-13 text-muted-foreground">Вам уже разрешены все подключённые модели.</p>
        ) : (
          <Field label="Модель">
            <Select label="Модель" value={model} onChange={setModel} placeholder="Выберите модель" options={closed.map((m) => ({ value: m.id, label: m.id, hint: zone(m.zone) }))} />
          </Field>
        ))}
      {kind === "rpm" &&
        (models.data.max_rpm === 0 ? (
          <p className="rounded-lg bg-wash px-3 py-2 text-13 text-muted-foreground">Частота запросов для вас не ограничена.</p>
        ) : (
          <Field label="Новый предел, запросов в минуту" hint={`Сейчас: ${models.data.max_rpm}.`}>
            <Input autoFocus inputMode="numeric" value={rpm} onChange={(e) => setRpm(e.target.value.replace(/\D/g, ""))} />
          </Field>
        ))}
      {kind === "budget" && (
        <Field label="Бюджет в месяц, ₽" hint="Личный бюджет на внешние модели. Должен быть больше нынешнего.">
          <Input autoFocus inputMode="numeric" value={limit} onChange={(e) => setLimit(e.target.value.replace(/\D/g, ""))} />
        </Field>
      )}
      <Field label="Обоснование" hint={left > 0 ? `Опишите задачу: ещё хотя бы ${left} знаков.` : "Руководитель увидит этот текст при рассмотрении."}>
        <Textarea required maxLength={1000} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Для какой задачи это нужно" />
      </Field>
      <ErrorNote>{act.error}</ErrorNote>
      <div className={cn("flex justify-end gap-2")}>
        <Button type="button" variant="outline" onClick={onBack}>
          Назад
        </Button>
        <Button type="submit" busy={act.busy} disabled={!params || left > 0}>
          Подать заявку
        </Button>
      </div>
    </form>
  );
}
