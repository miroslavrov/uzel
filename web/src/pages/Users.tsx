import { History, MoreHorizontal, Pencil, Plus, SearchX, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Button, Card, ConfirmDialog, Controller, DataTable, Dialog, DialogFooter, EmptyState, ErrorNote, Field, Input, List, ListItem, Menu, Page, PasswordInput, Pill, SearchInput, Select, SkeletonRows, Switch, rules, toast, useInfinite, useKept, useZodForm, z } from "../components/kit";
import { api, type AdminEvent, type Role, type User } from "../lib/api";
import { roleHint, roleLabel } from "../lib/session";
import { useData } from "../lib/useData";
import { cn, fmtDate, fmtDateTime } from "../lib/utils";

const actions: [RegExp, string][] = [
  [/^POST \/admin\/api\/keys$/, "Выпущен ключ"],
  [/^DELETE \/admin\/api\/keys/, "Отозван ключ"],
  [/^PUT \/admin\/api\/policy$/, "Изменена политика"],
  [/^POST \/admin\/api\/budgets$/, "Добавлен бюджет"],
  [/^DELETE \/admin\/api\/budgets/, "Удалён бюджет"],
  [/^POST \/admin\/api\/users$/, "Добавлен пользователь"],
  [/^PATCH \/admin\/api\/users/, "Изменён пользователь"],
  [/^DELETE \/admin\/api\/users/, "Удалён пользователь"],
  [/^PUT \/admin\/api\/me\/password$/, "Сменён свой пароль"],
  [/^PUT \/admin\/api\/catalog$/, "Изменены поставщики и модели"],
  [/^PUT \/admin\/api\/resilience$/, "Изменены параметры отказоустойчивости"],
  [/^POST \/admin\/api\/providers\/.*\/check$/, "Проверен поставщик"],
  [/^POST \/admin\/api\/check$/, "Проверен текст запроса"],
];
const actionLabel = (a: string) => actions.find(([re]) => re.test(a))?.[1] ?? a;

const roleTone = { admin: "blue", security: "orange", lead: "green", viewer: "muted", developer: "purple" } as const;
const roles: Role[] = ["viewer", "lead", "security", "admin"];

function Avatar({ name, muted }: { name: string; muted?: boolean }) {
  return <div className={cn("flex size-8 shrink-0 items-center justify-center rounded-full text-12 font-semibold uppercase", muted ? "bg-accent text-muted-foreground" : "bg-brand-tint text-brand")}>{name.slice(0, 2)}</div>;
}

// Audit — перечень действий в панели: виден администратору и офицеру безопасности.
export function Audit() {
  const events = useData(api.events, []);
  const [query, setQuery] = useState("");
  const [result, setResult] = useState<"" | "ok" | "denied">("");
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (events.data ?? []).filter((e) => (!result || (result === "denied") === e.status >= 400) && (!q || e.actor.toLowerCase().includes(q) || actionLabel(e.action).toLowerCase().includes(q)));
  }, [events.data, query, result]);
  const { visible, sentinel } = useInfinite(filtered, 40);

  return (
    <Page wide title="Действия" description="Кто и когда менял настройки шлюза, включая попытки, отклонённые из-за нехватки прав. Содержимое изменений и пароли сюда не попадают.">
      <ErrorNote>{events.error}</ErrorNote>
      <div className="flex flex-col gap-2 sm:flex-row">
        <SearchInput value={query} onChange={setQuery} placeholder="Поиск по действию или пользователю" className="sm:max-w-sm sm:flex-1" />
        <Select
          aria-label="Итог действия"
          className="sm:w-48"
          value={result}
          onChange={setResult}
          options={[
            { value: "", label: "Любой итог" },
            { value: "ok", label: "Выполнено", dot: "var(--success)" },
            { value: "denied", label: "Отклонено", dot: "var(--block)" },
          ]}
        />
      </div>
      <DataTable<AdminEvent>
        loading={!events.data && !events.error}
        rows={visible}
        rowKey={(e) => e.id}
        columns={[
          { key: "action", header: "Действие", cell: (e) => <span className="font-medium">{actionLabel(e.action)}</span>, className: "min-w-[200px]" },
          { key: "actor", header: "Кто", cell: (e) => <span className="font-mono text-12 text-muted-foreground">{e.actor}</span> },
          {
            key: "status",
            header: "Итог",
            cell: (e) =>
              e.status >= 400 ? (
                <Pill tone="red" dot>
                  Отклонено · {e.status}
                </Pill>
              ) : (
                <Pill tone="green" dot>
                  Выполнено
                </Pill>
              ),
          },
          { key: "time", header: "Когда", align: "right", cell: (e) => <span className="whitespace-nowrap text-12 text-muted-foreground">{fmtDateTime(e.time)}</span> },
        ]}
        empty={
          events.data?.length ? <EmptyState icon={<SearchX />} title="Ничего не найдено" hint="Под выбранные условия не подходит ни одно действие." /> : <EmptyState icon={<History />} title="Действий пока нет" hint="Здесь появятся изменения ключей, политики, бюджетов, моделей и учётных записей." />
        }
        footer={sentinel ?? undefined}
        maxHeight="calc(100dvh - 260px)"
      />
    </Page>
  );
}

export function Users() {
  const users = useData(api.users, []);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [deleting, setDeleting] = useState<User | null>(null);
  const [params] = useSearchParams();
  const [query, setQuery] = useState(params.get("q") ?? "");
  // Переход из палитры команд приносит строку поиска в адресе.
  useEffect(() => {
    const q = params.get("q");
    if (q) setQuery(q);
  }, [params]);
  const reload = () => users.reload().then(() => {});
  const keptEditing = useKept(editing);
  const keptDeleting = useKept(deleting);
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (users.data ?? []).filter((u) => !q || [u.login, u.name, u.team, roleLabel[u.role]].some((v) => v?.toLowerCase().includes(q)));
  }, [users.data, query]);

  return (
    <Page
      wide
      title="Пользователи"
      description="Учётные записи панели. Роль определяет, какие разделы пользователь видит и что может менять; изменение роли действует сразу."
      actions={
        <Button onClick={() => setCreating(true)}>
          <Plus /> Добавить пользователя
        </Button>
      }
    >
      <ErrorNote>{users.error}</ErrorNote>
      <SearchInput value={query} onChange={setQuery} placeholder="Поиск по имени, логину, команде, роли" className="sm:max-w-sm" />
      <Card>
        {!users.data ? (
          !users.error && <SkeletonRows />
        ) : filtered.length === 0 ? (
          <EmptyState icon={<SearchX />} title="Ничего не найдено" hint="Под запрос не подходит ни одна учётная запись." />
        ) : (
          <List key={query}>
            {filtered.map((u) => (
              <ListItem key={u.id} className="flex items-center gap-3 px-4 py-3.5">
                <Avatar name={u.name || u.login} muted={u.disabled} />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className={cn("truncate text-14 font-medium", u.disabled && "text-muted-foreground")}>{u.name || u.login}</span>
                    <Pill tone={roleTone[u.role]}>{roleLabel[u.role]}</Pill>
                    {u.team && <Pill>{u.team}</Pill>}
                    {u.disabled && <Pill tone="red">Отключён</Pill>}
                    {u.self && <Pill tone="green">Это вы</Pill>}
                  </div>
                  <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-12 text-muted-foreground">
                    <span className="font-mono">{u.login}</span>
                    <span>создан {fmtDate(u.created_at)}</span>
                  </div>
                </div>
                <Menu
                  trigger={
                    <Button variant="ghost" size="icon" aria-label={`Действия с пользователем ${u.login}`} className="shrink-0 text-muted-foreground">
                      <MoreHorizontal />
                    </Button>
                  }
                  items={[{ label: "Изменить", icon: <Pencil />, onSelect: () => setEditing(u) }, ...(u.self ? [] : [{ separator: true as const }, { label: "Удалить", icon: <Trash2 />, danger: true, onSelect: () => setDeleting(u) }])]}
                />
              </ListItem>
            ))}
          </List>
        )}
      </Card>

      <Dialog open={creating} onOpenChange={setCreating} title="Новый пользователь">
        <UserFields onDone={() => setCreating(false)} onSaved={reload} />
      </Dialog>
      <Dialog open={!!editing} onOpenChange={(v) => !v && setEditing(null)} title={`Пользователь ${keptEditing?.login ?? ""}`}>
        {keptEditing && <UserFields key={keptEditing.id} user={keptEditing} onDone={() => setEditing(null)} onSaved={reload} />}
      </Dialog>
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(v) => !v && setDeleting(null)}
        title="Удалить пользователя?"
        body={`Учётная запись «${keptDeleting?.login ?? ""}» будет удалена, её сеансы закроются сразу.`}
        confirm="Удалить"
        typeToConfirm={keptDeleting?.login}
        onConfirm={async () => {
          await api.deleteUser(deleting!.id);
          toast.success(`Пользователь ${deleting!.login} удалён`);
          await reload();
        }}
      />
    </Page>
  );
}

const userSchema = (editing: boolean) =>
  z
    .object({
      login: editing ? z.string() : rules.login,
      name: z.string().max(120, "Не длиннее 120 знаков"),
      role: z.enum(["admin", "security", "lead", "viewer"]),
      team: z.string().max(120, "Не длиннее 120 знаков"),
      password: editing ? z.string().refine((s) => s === "" || s.length >= 10, "Не короче 10 знаков") : rules.password,
      disabled: z.boolean(),
    })
    .refine((v) => v.role !== "lead" || v.team.trim() !== "", { path: ["team"], message: "Руководителю нужна команда" });

function UserFields({ user, onDone, onSaved }: { user?: User; onDone: () => void; onSaved: () => Promise<void> }) {
  const form = useZodForm(userSchema(!!user), { login: user?.login ?? "", name: user?.name ?? "", role: user?.role ?? "viewer", team: user?.team ?? "", password: "", disabled: user?.disabled ?? false });
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;
  const role = form.watch("role");

  const submit = form.handleSubmit(async (v) => {
    setError("");
    try {
      if (user) await api.updateUser(user.id, { name: v.name.trim(), role: v.role, team: v.team.trim(), disabled: v.disabled, ...(v.password ? { password: v.password } : {}) });
      else await api.createUser({ login: v.login.trim(), name: v.name.trim(), role: v.role, team: v.team.trim(), password: v.password });
      toast.success(user ? "Изменения сохранены" : `Пользователь ${v.login.trim()} добавлен`);
      await onSaved();
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  });

  return (
    <form onSubmit={submit} noValidate className="space-y-4">
      {!user && (
        <Field label="Логин" hint="Латинские буквы, цифры, точка, дефис. Изменить логин позже нельзя." error={errors.login?.message}>
          <Input autoFocus autoCapitalize="none" spellCheck={false} placeholder="ivanov" invalid={!!errors.login} {...form.register("login")} />
        </Field>
      )}
      <Field label="Имя" error={errors.name?.message}>
        <Input placeholder="Иван Иванов" {...form.register("name")} />
      </Field>
      <Controller
        control={form.control}
        name="role"
        render={({ field }) => (
          <Field as="div" label="Роль" hint={roleHint[field.value as Role]}>
            <Select aria-label="Роль" value={field.value} onChange={field.onChange} options={roles.map((r) => ({ value: r, label: roleLabel[r] }))} />
          </Field>
        )}
      />
      {role === "lead" && (
        <Field label="Команда" hint="Должна совпадать с командой, указанной в ключах." error={errors.team?.message}>
          <Input placeholder="Платформа" invalid={!!errors.team} {...form.register("team")} />
        </Field>
      )}
      <Field label={user ? "Новый пароль" : "Пароль"} hint={user ? "Оставьте пустым, чтобы не менять. После смены пароля сеансы пользователя закроются." : "Не короче 10 знаков. Передайте пароль пользователю лично."} error={errors.password?.message}>
        <PasswordInput autoComplete="new-password" invalid={!!errors.password} {...form.register("password")} />
      </Field>
      {user && <Controller control={form.control} name="disabled" render={({ field }) => <Switch checked={field.value} onChange={field.onChange} label="Отключить учётную запись" hint="Вход будет закрыт, открытые сеансы прекратятся сразу." />} />}
      <ErrorNote>{error}</ErrorNote>
      <DialogFooter>
        <Button variant="outline" onClick={onDone}>
          Отмена
        </Button>
        <Button type="submit" busy={isSubmitting}>
          {user ? "Сохранить" : "Добавить"}
        </Button>
      </DialogFooter>
    </form>
  );
}
