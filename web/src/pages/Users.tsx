import { Plus, Users as UsersIcon } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button, Card, Confirm, Dialog, Empty, ErrorNote, Field, Input, Loading, Page, Pill, Select } from "../components/ui";
import { api, type Role, type User } from "../lib/api";
import { roleHint, roleLabel } from "../lib/session";
import { useData } from "../lib/useData";
import { cn, fmtDate } from "../lib/utils";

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
];
const actionLabel = (a: string) => actions.find(([re]) => re.test(a))?.[1] ?? a;

const roleTone = { admin: "blue", security: "orange", lead: "green", viewer: "muted" } as const;
const roles: Role[] = ["viewer", "lead", "security", "admin"];

// Audit — перечень действий в панели: виден администратору и офицеру безопасности.
export function Audit() {
  const events = useData(api.events, []);
  return (
    <Page wide title="Действия" description="Кто и когда менял настройки шлюза, включая попытки, отклонённые из-за нехватки прав. Содержимое изменений и пароли сюда не попадают.">
      <ErrorNote>{events.error}</ErrorNote>
      <Card className="overflow-hidden">
        {!events.data ? (
          !events.error && <Loading />
        ) : events.data.length === 0 ? (
          <Empty icon={<UsersIcon />} title="Действий пока нет" hint="Здесь появятся изменения ключей, политики, бюджетов, моделей и учётных записей." />
        ) : (
          <div className="divide-y divide-border">
            {events.data.map((e) => (
              <div key={e.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-13">
                <span className="min-w-0 flex-1 basis-[220px]">{actionLabel(e.action)}</span>
                {e.status >= 400 && <Pill tone="red">Отклонено · {e.status}</Pill>}
                <span className="font-mono text-12 text-muted-foreground">{e.actor}</span>
                <span className="text-12 text-muted-foreground">{fmtDate(e.time)}</span>
              </div>
            ))}
          </div>
        )}
      </Card>
    </Page>
  );
}

export function Users() {
  const users = useData(api.users, []);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [deleting, setDeleting] = useState<User | null>(null);
  const reload = () => users.reload().then(() => {});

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
      <Card className="overflow-hidden">
        {!users.data ? (
          !users.error && <Loading />
        ) : (
          <div className="divide-y divide-border">
            {users.data.map((u) => (
              <div key={u.id} className="flex flex-col gap-3 px-4 py-3.5 sm:flex-row sm:items-center">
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
                <div className="flex gap-2 self-start sm:self-center">
                  <Button variant="outline" onClick={() => setEditing(u)}>
                    Изменить
                  </Button>
                  {!u.self && (
                    <Button variant="danger-outline" onClick={() => setDeleting(u)}>
                      Удалить
                    </Button>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      <UserForm open={creating} onOpenChange={setCreating} onSaved={reload} />
      <UserForm open={!!editing} user={editing ?? undefined} onOpenChange={(v) => !v && setEditing(null)} onSaved={reload} />
      <Confirm
        open={!!deleting}
        onOpenChange={(v) => !v && setDeleting(null)}
        title="Удалить пользователя?"
        body={`Учётная запись «${deleting?.login ?? ""}» будет удалена, её сеансы закроются сразу.`}
        confirm="Удалить"
        onConfirm={async () => {
          await api.deleteUser(deleting!.id);
          await reload();
        }}
      />
    </Page>
  );
}

function UserForm({ open, onOpenChange, user, onSaved }: { open: boolean; onOpenChange: (v: boolean) => void; user?: User; onSaved: () => Promise<void> }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={user ? `Пользователь ${user.login}` : "Новый пользователь"}>
      {open && <UserFields user={user} onDone={() => onOpenChange(false)} onSaved={onSaved} />}
    </Dialog>
  );
}

function UserFields({ user, onDone, onSaved }: { user?: User; onDone: () => void; onSaved: () => Promise<void> }) {
  const [login, setLogin] = useState(user?.login ?? "");
  const [name, setName] = useState(user?.name ?? "");
  const [role, setRole] = useState<Role>(user?.role ?? "viewer");
  const [team, setTeam] = useState(user?.team ?? "");
  const [disabled, setDisabled] = useState(user?.disabled ?? false);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      if (user)
        await api.updateUser(user.id, {
          name,
          role,
          team,
          disabled,
          ...(password ? { password } : {}),
        });
      else await api.createUser({ login, name, role, team, password });
      await onSaved();
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      {!user && (
        <Field label="Логин" hint="Латинские буквы, цифры, точка, дефис. Изменить логин позже нельзя.">
          <Input required autoFocus autoCapitalize="none" spellCheck={false} value={login} onChange={(e) => setLogin(e.target.value)} placeholder="ivanov" />
        </Field>
      )}
      <Field label="Имя">
        <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Иван Иванов" />
      </Field>
      <Field label="Роль" hint={roleHint[role]}>
        <Select value={role} onChange={(e) => setRole(e.target.value as Role)}>
          {roles.map((r) => (
            <option key={r} value={r}>
              {roleLabel[r]}
            </option>
          ))}
        </Select>
      </Field>
      {role === "lead" && (
        <Field label="Команда" hint="Должна совпадать с командой, указанной в ключах.">
          <Input required value={team} onChange={(e) => setTeam(e.target.value)} placeholder="Платформа" />
        </Field>
      )}
      <Field label={user ? "Новый пароль" : "Пароль"} hint={user ? "Оставьте пустым, чтобы не менять. После смены пароля сеансы пользователя закроются." : "Не короче 10 знаков. Передайте пароль пользователю лично."}>
        <Input type="password" required={!user} minLength={10} autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
      </Field>
      {user && (
        <label className="flex items-start gap-2.5 text-13">
          <input type="checkbox" className="mt-0.5 size-4 accent-[var(--brand)]" checked={disabled} onChange={(e) => setDisabled(e.target.checked)} />
          <span>
            Отключить учётную запись
            <span className="block text-12 text-muted-foreground">Вход будет закрыт, открытые сеансы прекратятся сразу.</span>
          </span>
        </label>
      )}
      <ErrorNote>{error}</ErrorNote>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onDone}>
          Отмена
        </Button>
        <Button type="submit" busy={busy}>
          {user ? "Сохранить" : "Добавить"}
        </Button>
      </div>
    </form>
  );
}
