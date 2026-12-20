import { KeyRound, Plus } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button, Card, Confirm, CopyButton, Dialog, Empty, ErrorNote, Field, Input, Loading, Page, Pill } from "../components/ui";
import { api, type Key, type Model } from "../lib/api";
import { Can, useSession } from "../lib/session";
import { useData } from "../lib/useData";
import { cn, fmtDate } from "../lib/utils";

function keyState(k: Key): { label: string; tone: "green" | "red" | "orange" } {
  if (k.revoked_at) return { label: "Отозван", tone: "red" };
  if (k.expires_at && new Date(k.expires_at) < new Date()) return { label: "Просрочен", tone: "orange" };
  return { label: "Действует", tone: "green" };
}

export function Keys() {
  const keys = useData(api.keys, []);
  const models = useData(api.models, []);
  const [creating, setCreating] = useState(false);
  const [secret, setSecret] = useState<{ name: string; value: string } | null>(null);
  const [revoking, setRevoking] = useState<Key | null>(null);

  return (
    <Page
      wide
      title="Ключи"
      description="Виртуальные ключи выдаются сотрудникам и инструментам вместо ключей поставщиков. Ключ можно ограничить по моделям и частоте запросов и отозвать в любой момент."
      actions={
        <Can perm="keys.issue">
          <Button onClick={() => setCreating(true)}>
            <Plus /> Выпустить ключ
          </Button>
        </Can>
      }
    >
      <ErrorNote>{keys.error}</ErrorNote>
      <Card className="overflow-hidden">
        {!keys.data ? (
          !keys.error && <Loading />
        ) : keys.data.length === 0 ? (
          <Empty
            icon={<KeyRound />}
            title="Ключей пока нет"
            hint="Выпустите первый ключ и укажите его в инструменте вместе с адресом шлюза."
            action={
              <Can perm="keys.issue">
                <Button onClick={() => setCreating(true)}>Выпустить ключ</Button>
              </Can>
            }
          />
        ) : (
          <div className="divide-y divide-border">
            {keys.data.map((k) => {
              const st = keyState(k);
              const active = st.tone === "green";
              return (
                <div key={k.id} className="flex flex-col gap-3 px-4 py-3.5 sm:flex-row sm:items-center">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className={cn("truncate text-14 font-medium", !active && "text-muted-foreground")}>{k.name}</span>
                      <Pill tone={st.tone}>{st.label}</Pill>
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-12 text-muted-foreground">
                      <span className="font-mono">{k.prefix}…</span>
                      {[k.owner, k.team, k.project].filter(Boolean).map((v) => (
                        <span key={v}>{v}</span>
                      ))}
                      <span>создан {fmtDate(k.created_at)}</span>
                      {k.expires_at && <span>до {fmtDate(k.expires_at)}</span>}
                    </div>
                    <div className="mt-2 flex flex-wrap gap-1">
                      {k.models.length ? k.models.map((m) => <Pill key={m}>{m}</Pill>) : <Pill>все модели</Pill>}
                      <Pill>{k.rpm ? `${k.rpm} запросов в минуту` : "без предела частоты"}</Pill>
                    </div>
                  </div>
                  {active && (
                    <Can perm="keys.revoke">
                      <Button variant="danger-outline" onClick={() => setRevoking(k)} className="self-start sm:self-center">
                        Отозвать
                      </Button>
                    </Can>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <CreateKey
        open={creating}
        onOpenChange={setCreating}
        models={models.data?.models ?? []}
        onCreated={(name, value) => {
          setCreating(false);
          setSecret({ name, value });
          keys.reload();
        }}
      />
      <Dialog open={!!secret} onOpenChange={(v) => !v && setSecret(null)} title="Ключ выпущен" description={`Скопируйте ключ «${secret?.name ?? ""}» сейчас. Шлюз хранит только его хеш, поэтому показать ключ повторно нельзя.`}>
        <div className="break-all rounded-lg border border-border bg-wash p-3 font-mono text-12">{secret?.value}</div>
        <div className="mt-4 flex justify-end gap-2">
          {secret && <CopyButton text={secret.value} />}
          <Button onClick={() => setSecret(null)}>Готово</Button>
        </div>
      </Dialog>
      <Confirm
        open={!!revoking}
        onOpenChange={(v) => !v && setRevoking(null)}
        title="Отозвать ключ?"
        body={`Ключ «${revoking?.name ?? ""}» перестанет действовать сразу. Отменить отзыв нельзя — придётся выпустить новый ключ.`}
        confirm="Отозвать"
        onConfirm={async () => {
          await api.revokeKey(revoking!.id);
          await keys.reload();
        }}
      />
    </Page>
  );
}

const empty = {
  name: "",
  owner: "",
  team: "",
  project: "",
  rpm: "",
  expires: "",
};

function CreateKey({ open, onOpenChange, models, onCreated }: { open: boolean; onOpenChange: (v: boolean) => void; models: Model[]; onCreated: (name: string, secret: string) => void }) {
  const [form, setForm] = useState(empty);
  // Руководитель выпускает ключи только своей команде.
  const { user } = useSession();
  const ownTeam = user.role === "lead" ? user.team : "";
  const [allowed, setAllowed] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const set = (k: keyof typeof empty) => (e: { target: { value: string } }) => setForm({ ...form, [k]: e.target.value });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const res = await api.createKey({
        name: form.name,
        owner: form.owner,
        team: ownTeam || form.team,
        project: form.project,
        rpm: Number(form.rpm) || 0,
        models: allowed,
        expires_at: form.expires ? new Date(form.expires + "T23:59:59").toISOString() : undefined,
      });
      setForm(empty);
      setAllowed([]);
      onCreated(res.key.name, res.secret);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="Новый ключ" wide>
      <form onSubmit={submit} className="space-y-4">
        <Field label="Название" hint="Чтобы узнавать ключ в журнале: чей он и для чего.">
          <Input required autoFocus value={form.name} onChange={set("name")} placeholder="Ноутбук Иванова, Cursor" />
        </Field>
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label="Владелец">
            <Input value={form.owner} onChange={set("owner")} placeholder="ivanov" />
          </Field>
          <Field label="Команда">
            <Input value={ownTeam || form.team} disabled={!!ownTeam} onChange={set("team")} placeholder="Платформа" />
          </Field>
          <Field label="Проект">
            <Input value={form.project} onChange={set("project")} placeholder="Биллинг" />
          </Field>
        </div>
        <div>
          <div className="mb-1.5 text-13 font-medium">Разрешённые модели</div>
          <div className="flex flex-wrap gap-1.5">
            {models.map((m) => {
              const on = allowed.includes(m.id);
              return (
                <button
                  key={m.id}
                  type="button"
                  aria-pressed={on}
                  onClick={() => setAllowed(on ? allowed.filter((x) => x !== m.id) : [...allowed, m.id])}
                  className={cn("inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-13 touch:h-9", on ? "border-brand bg-brand-tint text-foreground" : "border-border text-muted-foreground hover:bg-accent")}
                >
                  <span
                    className="size-1.5 rounded-full"
                    style={{
                      background: m.zone === "local" ? "var(--local)" : "var(--external)",
                    }}
                  />
                  {m.id}
                </button>
              );
            })}
          </div>
          <div className="mt-1.5 text-12 text-muted-foreground">{allowed.length ? "Ключ сможет обращаться только к выбранным моделям." : "Ничего не выбрано — ключу доступны все модели."}</div>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Запросов в минуту" hint="Пусто — без ограничения.">
            <Input type="number" min={0} inputMode="numeric" value={form.rpm} onChange={set("rpm")} placeholder="60" />
          </Field>
          <Field label="Действует до" hint="Пусто — бессрочно.">
            <Input type="date" value={form.expires} onChange={set("expires")} />
          </Field>
        </div>
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" busy={busy} disabled={!form.name.trim()}>
            Выпустить
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
