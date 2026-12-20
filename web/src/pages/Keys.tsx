import { Ban, KeyRound, MoreHorizontal, Plus, SearchX } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Button, Card, Checkbox, ConfirmDialog, Controller, CopyButton, DatePicker, Dialog, DialogFooter, EmptyState, ErrorNote, Field, Input, List, ListItem, Menu, Page, Pill, SearchInput, Segmented, SkeletonRows, Tooltip, rules, toISODate, toNumber, toast, useInfinite, useKept, useZodForm, z } from "../components/kit";
import { api, type Key, type Model } from "../lib/api";
import { Can, useSession } from "../lib/session";
import { useData } from "../lib/useData";
import { cn, fmtDate, plural } from "../lib/utils";

type State = "active" | "revoked" | "expired";

function keyState(k: Key): { state: State; label: string; tone: "green" | "red" | "orange" } {
  if (k.revoked_at) return { state: "revoked", label: "Отозван", tone: "red" };
  if (k.expires_at && new Date(k.expires_at) < new Date()) return { state: "expired", label: "Просрочен", tone: "orange" };
  return { state: "active", label: "Действует", tone: "green" };
}

export function Keys() {
  const keys = useData(api.keys, []);
  const models = useData(api.models, []);
  const { can } = useSession();
  const [creating, setCreating] = useState(false);
  const [secret, setSecret] = useState<{ name: string; value: string } | null>(null);
  const [revoking, setRevoking] = useState<Key | null>(null);
  const [params] = useSearchParams();
  const [query, setQuery] = useState(params.get("q") ?? "");
  // Переход из палитры команд приносит строку поиска в адресе.
  useEffect(() => {
    const q = params.get("q");
    if (q) setQuery(q);
  }, [params]);
  const [filter, setFilter] = useState<"all" | "active" | "inactive">("all");
  const shownSecret = useKept(secret);
  const shownRevoking = useKept(revoking);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (keys.data ?? []).filter((k) => {
      const active = keyState(k).state === "active";
      if (filter === "active" && !active) return false;
      if (filter === "inactive" && active) return false;
      return !q || [k.name, k.owner, k.team, k.project, k.prefix].some((v) => v?.toLowerCase().includes(q));
    });
  }, [keys.data, query, filter]);
  const { visible, sentinel } = useInfinite(filtered, 25);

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
      {!!keys.data?.length && (
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <SearchInput value={query} onChange={setQuery} placeholder="Поиск по названию, владельцу, команде" className="sm:max-w-sm sm:flex-1" />
          <Segmented
            label="Состояние ключа"
            value={filter}
            onChange={setFilter}
            items={[
              { value: "all", label: "Все" },
              { value: "active", label: "Действуют" },
              { value: "inactive", label: "Недействующие" },
            ]}
          />
          <span className="text-12 text-muted-foreground sm:ml-auto">
            {filtered.length} {plural(filtered.length, "ключ", "ключа", "ключей")}
          </span>
        </div>
      )}
      <Card>
        {!keys.data ? (
          !keys.error && <SkeletonRows />
        ) : keys.data.length === 0 ? (
          <EmptyState
            icon={<KeyRound />}
            title="Ключей пока нет"
            hint="Выпустите первый ключ и укажите его в инструменте вместе с адресом шлюза."
            action={
              <Can perm="keys.issue">
                <Button onClick={() => setCreating(true)}>Выпустить ключ</Button>
              </Can>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState icon={<SearchX />} title="Ничего не найдено" hint="Под выбранные условия не подходит ни один ключ." />
        ) : (
          <>
            <List key={query + filter}>
              {visible.map((k) => {
                const st = keyState(k);
                const active = st.state === "active";
                return (
                  <ListItem key={k.id} className="flex items-start gap-3 px-4 py-3.5 sm:items-center">
                    <div className={cn("mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg sm:mt-0", active ? "bg-brand-tint text-brand" : "bg-accent text-muted-foreground")}>
                      <KeyRound className="size-4" />
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className={cn("truncate text-14 font-medium", !active && "text-muted-foreground")}>{k.name}</span>
                        <Pill tone={st.tone} dot>
                          {st.label}
                        </Pill>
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
                    {active && can("keys.revoke") && (
                      <Menu
                        trigger={
                          <Button variant="ghost" size="icon" aria-label={`Действия с ключом ${k.name}`} className="shrink-0 text-muted-foreground">
                            <MoreHorizontal />
                          </Button>
                        }
                        items={[{ label: "Отозвать ключ", icon: <Ban />, danger: true, onSelect: () => setRevoking(k) }]}
                      />
                    )}
                  </ListItem>
                );
              })}
            </List>
            {sentinel}
          </>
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
      <Dialog open={!!secret} onOpenChange={(v) => !v && setSecret(null)} title="Ключ выпущен" description={`Скопируйте ключ «${shownSecret?.name ?? ""}» сейчас. Шлюз хранит только его хеш, поэтому показать ключ повторно нельзя.`}>
        <div className="break-all rounded-lg border border-border bg-wash p-3 font-mono text-12">{shownSecret?.value}</div>
        <DialogFooter>
          {shownSecret && <CopyButton text={shownSecret.value} />}
          <Button onClick={() => setSecret(null)}>Готово</Button>
        </DialogFooter>
      </Dialog>
      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(v) => !v && setRevoking(null)}
        title="Отозвать ключ?"
        body={`Ключ «${shownRevoking?.name ?? ""}» перестанет действовать сразу. Отменить отзыв нельзя — придётся выпустить новый ключ.`}
        confirm="Отозвать"
        typeToConfirm={shownRevoking?.name}
        onConfirm={async () => {
          await api.revokeKey(revoking!.id);
          toast.success(`Ключ «${revoking!.name}» отозван`);
          await keys.reload();
        }}
      />
    </Page>
  );
}

const schema = z.object({
  name: rules.required("Дайте ключу название").max(120, "Не длиннее 120 знаков"),
  owner: z.string().max(120, "Не длиннее 120 знаков"),
  team: z.string().max(120, "Не длиннее 120 знаков"),
  project: z.string().max(120, "Не длиннее 120 знаков"),
  rpm: rules.amount({ integer: true, optional: true }),
  expires: z.string(),
  models: z.array(z.string()),
});

const empty = { name: "", owner: "", team: "", project: "", rpm: "", expires: "", models: [] as string[] };

function CreateKey({ open, onOpenChange, models, onCreated }: { open: boolean; onOpenChange: (v: boolean) => void; models: Model[]; onCreated: (name: string, secret: string) => void }) {
  // Руководитель выпускает ключи только своей команде.
  const { user } = useSession();
  const ownTeam = user.role === "lead" ? user.team : "";
  const form = useZodForm(schema, empty);
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;

  const submit = form.handleSubmit(async (v) => {
    setError("");
    try {
      const res = await api.createKey({
        name: v.name.trim(),
        owner: v.owner.trim(),
        team: ownTeam || v.team.trim(),
        project: v.project.trim(),
        rpm: toNumber(v.rpm),
        models: v.models,
        expires_at: v.expires ? new Date(v.expires + "T23:59:59").toISOString() : undefined,
      });
      form.reset(empty);
      onCreated(res.key.name, res.secret);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="Новый ключ" wide>
      <form onSubmit={submit} noValidate className="space-y-4">
        <Field label="Название" hint="Чтобы узнавать ключ в журнале: чей он и для чего." error={errors.name?.message}>
          <Input autoFocus placeholder="Ноутбук Иванова, Cursor" invalid={!!errors.name} {...form.register("name")} />
        </Field>
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label="Владелец" error={errors.owner?.message}>
            <Input placeholder="ivanov" {...form.register("owner")} />
          </Field>
          <Field label="Команда" error={errors.team?.message}>
            {ownTeam ? <Input value={ownTeam} disabled readOnly /> : <Input placeholder="Платформа" {...form.register("team")} />}
          </Field>
          <Field label="Проект" error={errors.project?.message}>
            <Input placeholder="Биллинг" {...form.register("project")} />
          </Field>
        </div>
        <Controller
          control={form.control}
          name="models"
          render={({ field }) => (
            <Field as="div" label="Разрешённые модели" hint={field.value.length ? "Ключ сможет обращаться только к выбранным моделям." : "Ничего не выбрано — ключу доступны все модели."}>
              <div className="grid gap-x-4 gap-y-2 rounded-lg border border-border p-3 sm:grid-cols-2">
                {models.map((m) => (
                  <Checkbox
                    key={m.id}
                    checked={field.value.includes(m.id)}
                    onChange={(on) => field.onChange(on ? [...field.value, m.id] : field.value.filter((x) => x !== m.id))}
                    label={
                      <span className="inline-flex items-center gap-1.5">
                        <Tooltip content={m.zone === "local" ? "Локальная модель: данные не покидают контур" : "Внешняя модель"}>
                          <span tabIndex={-1} className="size-1.5 rounded-full" style={{ background: m.zone === "local" ? "var(--local)" : "var(--external)" }} />
                        </Tooltip>
                        <span className="font-mono text-12">{m.id}</span>
                      </span>
                    }
                  />
                ))}
                {!models.length && <span className="text-13 text-muted-foreground">Модели ещё не подключены.</span>}
              </div>
            </Field>
          )}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Запросов в минуту" hint="Пусто — без ограничения." error={errors.rpm?.message}>
            <Input inputMode="numeric" placeholder="60" invalid={!!errors.rpm} {...form.register("rpm")} />
          </Field>
          <Controller control={form.control} name="expires" render={({ field }) => (
            <Field as="div" label="Действует до" hint="Пусто — бессрочно.">
              <DatePicker value={field.value} onChange={field.onChange} min={toISODate(new Date())} placeholder="Бессрочно" aria-label="Действует до" />
            </Field>
          )} />
        </div>
        <ErrorNote>{error}</ErrorNote>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" busy={isSubmitting}>
            Выпустить
          </Button>
        </DialogFooter>
      </form>
    </Dialog>
  );
}
