import { Plus, Trash2, Wallet } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button, Card, Confirm, Dialog, Empty, ErrorNote, Field, Input, Loading, Meter, Page, Pill, Select } from "../components/ui";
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
        !budgets.error && <Loading />
      ) : budgets.data.length === 0 ? (
        <Card>
          <Empty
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
        <div className="grid gap-3 sm:grid-cols-2">
          {budgets.data.map((b) => {
            const over = b.spent >= b.limit;
            const near = !over && b.spent >= b.limit * 0.8;
            return (
              <Card key={b.id} className="p-4">
                <div className="flex items-start gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-14 font-medium">{b.scope === "global" ? "Вся установка" : b.scope === "key" ? keyName(b.subject) : b.subject}</div>
                    <div className="mt-0.5 text-12 text-muted-foreground">
                      {scopeLabel[b.scope]} · {b.period === "day" ? "на сутки" : "на месяц"}
                    </div>
                  </div>
                  {over ? <Pill tone="red">Исчерпан</Pill> : near ? <Pill tone="orange">Почти исчерпан</Pill> : null}
                  <Can perm="budgets.write">
                    <Button variant="ghost" size="icon" aria-label="Удалить бюджет" hidden={lead && b.scope !== "key"} className="-mr-1.5 -mt-1.5 text-muted-foreground hover:text-destructive" onClick={() => setDeleting(b)}>
                      <Trash2 />
                    </Button>
                  </Can>
                </div>
                <div className="mb-2 mt-4 flex items-baseline gap-2">
                  <span className="text-18 font-medium tabular-nums">{rub(b.spent)}</span>
                  <span className="text-13 text-muted-foreground">из {rub(b.limit)}</span>
                  <span className="ml-auto text-13 tabular-nums text-muted-foreground">{percent(b.spent, b.limit)}</span>
                </div>
                <Meter value={b.spent} max={b.limit} tone={over ? "var(--block)" : near ? "var(--waiting)" : "var(--brand)"} />
              </Card>
            );
          })}
        </div>
      )}
      <p className="text-12 text-muted-foreground">Сутки и месяц считаются по времени UTC.</p>

      <CreateBudget
        open={creating}
        onOpenChange={setCreating}
        keys={keys.data ?? []}
        onCreated={() => {
          setCreating(false);
          budgets.reload();
        }}
      />
      <Confirm
        open={!!deleting}
        onOpenChange={(v) => !v && setDeleting(null)}
        title="Удалить бюджет?"
        body="Ограничение перестанет действовать сразу. Накопленная статистика расходов сохранится."
        confirm="Удалить"
        onConfirm={async () => {
          await api.deleteBudget(deleting!.id);
          await budgets.reload();
        }}
      />
    </Page>
  );
}

function CreateBudget({ open, onOpenChange, keys, onCreated }: { open: boolean; onOpenChange: (v: boolean) => void; keys: Key[]; onCreated: () => void }) {
  // Руководитель команды делит бюджет между ключами своей команды; остальные области задаёт администратор.
  const lead = useSession().user.role === "lead";
  const [scope, setScope] = useState<Scope>(lead ? "key" : "global");
  const [subject, setSubject] = useState("");
  const [period, setPeriod] = useState("month");
  const [limit, setLimit] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const known = scope === "owner" || scope === "team" || scope === "project" ? [...new Set(keys.map((k) => k[scope]).filter(Boolean))] : [];
  const activeKeys = keys.filter((k) => !k.revoked_at);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.createBudget({
        scope,
        subject,
        period,
        limit: Number(limit.replace(",", ".")),
      });
      setSubject("");
      setLimit("");
      onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="Новый бюджет">
      <form onSubmit={submit} className="space-y-4">
        <Field label="На что действует">
          <Select
            value={scope}
            onChange={(e) => {
              setScope(e.target.value as Scope);
              setSubject("");
            }}
          >
            {(lead ? (["key"] as Scope[]) : scopes).map((s) => (
              <option key={s} value={s}>
                {scopeLabel[s]}
              </option>
            ))}
          </Select>
        </Field>
        {scope === "key" && (
          <Field label="Ключ">
            <Select required value={subject} onChange={(e) => setSubject(e.target.value)}>
              <option value="" disabled>
                Выберите ключ
              </option>
              {activeKeys.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
        {scope !== "global" && scope !== "key" && (
          <Field label={scopeLabel[scope]} hint="Должно совпадать со значением, указанным в ключах.">
            <Input required list="budget-subjects" value={subject} onChange={(e) => setSubject(e.target.value)} />
            <datalist id="budget-subjects">
              {known.map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          </Field>
        )}
        <div className="grid grid-cols-2 gap-4">
          <Field label="Период">
            <Select value={period} onChange={(e) => setPeriod(e.target.value)}>
              <option value="month">Месяц</option>
              <option value="day">Сутки</option>
            </Select>
          </Field>
          <Field label="Предел, ₽">
            <Input required inputMode="decimal" value={limit} onChange={(e) => setLimit(e.target.value)} placeholder="5000" />
          </Field>
        </div>
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" busy={busy}>
            Добавить
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
