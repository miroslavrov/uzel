import { Plus, Trash2, Wallet } from "lucide-react";
import { useState } from "react";
import { Button, Card, Combobox, ConfirmDialog, Controller, Counter, Dialog, DialogFooter, EmptyState, ErrorNote, Field, HoverCard, Input, Meter, Page, Pill, Select, SkeletonCards, Stagger, StaggerItem, Tooltip, rules, toNumber, toast, useKept, useZodForm, z } from "../components/kit";
import { api, type Budget, type Key, type Scope } from "../lib/api";
import { scopeLabel } from "../lib/labels";
import { Can, useSession } from "../lib/session";
import { useData } from "../lib/useData";
import { percent, rub } from "../lib/utils";

const scopes: Scope[] = ["global", "team", "project", "owner", "key"];

export function Budgets() {
  const budgets = useData(api.budgets, []);
  const keys = useData(api.keys, []);
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<Budget | null>(null);
  const lead = useSession().user.role === "lead";
  const keyName = (id: string) => keys.data?.find((k) => k.id === id)?.name ?? id;
  const title = (b: Budget) => (b.scope === "global" ? "Вся установка" : b.scope === "key" ? keyName(b.subject) : b.subject);
  const kept = useKept(deleting);

  return (
    <Page
      title="Бюджеты"
      description="Предел расходов на внешние модели за сутки или месяц. Когда бюджет исчерпан, шлюз отклоняет запросы к внешним моделям, а локальные остаются доступны."
      actions={
        <Can perm="budgets.write">
          <Button onClick={() => setCreating(true)}>
            <Plus /> Добавить бюджет
          </Button>
        </Can>
      }
    >
      <ErrorNote>{budgets.error}</ErrorNote>
      {!budgets.data ? (
        !budgets.error && <SkeletonCards count={2} className="!grid-cols-1 sm:!grid-cols-2" />
      ) : budgets.data.length === 0 ? (
        <Card>
          <EmptyState
            icon={<Wallet />}
            title="Бюджеты не заданы"
            hint="Сейчас расходы ничем не ограничены. Добавьте предел для всей установки, команды, проекта, владельца или отдельного ключа."
            action={
              <Can perm="budgets.write">
                <Button onClick={() => setCreating(true)}>Добавить бюджет</Button>
              </Can>
            }
          />
        </Card>
      ) : (
        <Stagger className="grid gap-3 sm:grid-cols-2">
          {budgets.data.map((b) => {
            const over = b.spent >= b.limit;
            const near = !over && b.spent >= b.limit * 0.8;
            return (
              <StaggerItem key={b.id}>
                <HoverCard className="p-4">
                  <div className="flex items-start gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-14 font-medium">{title(b)}</div>
                      <div className="mt-0.5 text-12 text-muted-foreground">
                        {scopeLabel[b.scope]} · {b.period === "day" ? "на сутки" : "на месяц"}
                      </div>
                    </div>
                    {over ? (
                      <Pill tone="red" dot>
                        Исчерпан
                      </Pill>
                    ) : near ? (
                      <Pill tone="orange" dot>
                        Почти исчерпан
                      </Pill>
                    ) : null}
                    <Can perm="budgets.write">
                      {!(lead && b.scope !== "key") && (
                        <Tooltip content="Удалить бюджет">
                          <Button variant="ghost" size="icon" aria-label="Удалить бюджет" className="-mr-1.5 -mt-1.5 text-muted-foreground hover:text-destructive" onClick={() => setDeleting(b)}>
                            <Trash2 />
                          </Button>
                        </Tooltip>
                      )}
                    </Can>
                  </div>
                  <div className="mb-2 mt-4 flex items-baseline gap-2">
                    <Counter value={b.spent} format={rub} className="text-18 font-medium" />
                    <span className="text-13 text-muted-foreground">из {rub(b.limit)}</span>
                    <span className="ml-auto text-13 tabular-nums text-muted-foreground">{percent(b.spent, b.limit)}</span>
                  </div>
                  <Meter value={b.spent} max={b.limit} tone={over ? "var(--block)" : near ? "var(--waiting)" : "var(--brand)"} />
                </HoverCard>
              </StaggerItem>
            );
          })}
        </Stagger>
      )}
      <p className="text-12 text-muted-foreground">Сутки и месяц считаются по времени UTC.</p>

      <CreateBudget
        open={creating}
        onOpenChange={setCreating}
        keys={keys.data ?? []}
        onCreated={() => {
          setCreating(false);
          toast.success("Бюджет добавлен");
          budgets.reload();
        }}
      />
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(v) => !v && setDeleting(null)}
        title="Удалить бюджет?"
        body="Ограничение перестанет действовать сразу. Накопленная статистика расходов сохранится."
        confirm="Удалить"
        typeToConfirm={kept ? title(kept) : undefined}
        onConfirm={async () => {
          await api.deleteBudget(deleting!.id);
          toast.success("Бюджет удалён");
          await budgets.reload();
        }}
      />
    </Page>
  );
}

const schema = z
  .object({
    scope: z.enum(["global", "key", "owner", "team", "project"]),
    subject: z.string(),
    period: z.enum(["day", "month"]),
    limit: rules.amount({ min: 0.01 }),
  })
  .refine((v) => v.scope === "global" || v.subject.trim() !== "", { path: ["subject"], message: "Укажите, на что действует бюджет" });

function CreateBudget({ open, onOpenChange, keys, onCreated }: { open: boolean; onOpenChange: (v: boolean) => void; keys: Key[]; onCreated: () => void }) {
  // Руководитель команды делит бюджет между ключами своей команды; остальные области задаёт администратор.
  const lead = useSession().user.role === "lead";
  const defaults = { scope: (lead ? "key" : "global") as Scope, subject: "", period: "month" as const, limit: "" };
  const form = useZodForm(schema, defaults);
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;
  const scope = form.watch("scope");

  const known = scope === "owner" || scope === "team" || scope === "project" ? [...new Set(keys.map((k) => k[scope]).filter(Boolean))] : [];
  const activeKeys = keys.filter((k) => !k.revoked_at);

  const submit = form.handleSubmit(async (v) => {
    setError("");
    try {
      await api.createBudget({ scope: v.scope, subject: v.scope === "global" ? "" : v.subject.trim(), period: v.period, limit: toNumber(v.limit) });
      form.reset(defaults);
      onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="Новый бюджет">
      <form onSubmit={submit} noValidate className="space-y-4">
        <Controller
          control={form.control}
          name="scope"
          render={({ field }) => (
            <Field as="div" label="На что действует">
              <Select
                aria-label="На что действует"
                value={field.value}
                onChange={(v) => {
                  field.onChange(v);
                  form.setValue("subject", "");
                  form.clearErrors("subject");
                }}
                options={(lead ? (["key"] as Scope[]) : scopes).map((s) => ({ value: s, label: scopeLabel[s] }))}
              />
            </Field>
          )}
        />
        {scope !== "global" && (
          <Controller
            control={form.control}
            name="subject"
            render={({ field }) =>
              scope === "key" ? (
                <Field as="div" label="Ключ" error={errors.subject?.message}>
                  <Combobox aria-label="Ключ" value={field.value} onChange={field.onChange} invalid={!!errors.subject} placeholder="Выберите ключ" searchPlaceholder="Поиск ключа…" options={activeKeys.map((k) => ({ value: k.id, label: k.name, hint: [k.owner, k.team].filter(Boolean).join(" · ") || undefined }))} />
                </Field>
              ) : (
                <Field as="div" label={scopeLabel[scope]} hint="Должно совпадать со значением, указанным в ключах." error={errors.subject?.message}>
                  <Combobox aria-label={scopeLabel[scope]} value={field.value} onChange={field.onChange} invalid={!!errors.subject} allowCustom placeholder="Выберите или введите" searchPlaceholder="Поиск или новое значение…" emptyText="Начните вводить значение" options={known.map((v) => ({ value: v }))} />
                </Field>
              )
            }
          />
        )}
        <div className="grid grid-cols-2 gap-4">
          <Controller
            control={form.control}
            name="period"
            render={({ field }) => (
              <Field as="div" label="Период">
                <Select
                  aria-label="Период"
                  value={field.value}
                  onChange={field.onChange}
                  options={[
                    { value: "month", label: "Месяц" },
                    { value: "day", label: "Сутки" },
                  ]}
                />
              </Field>
            )}
          />
          <Field label="Предел, ₽" error={errors.limit?.message}>
            <Input inputMode="decimal" placeholder="5000" invalid={!!errors.limit} {...form.register("limit")} />
          </Field>
        </div>
        <ErrorNote>{error}</ErrorNote>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" busy={isSubmitting}>
            Добавить
          </Button>
        </DialogFooter>
      </form>
    </Dialog>
  );
}
