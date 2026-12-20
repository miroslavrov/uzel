import { Link2, MoreHorizontal, Pencil, ShieldOff, UserCheck, UserPlus, UserX, Users } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button, Card, ConfirmDialog as Confirm, Dialog, EmptyState as Empty, ErrorNote, Field, Input, Page, Pill } from "../../components/kit";
import { Loading } from "../cabinet/ui";
import { api, cabinet, type InviteLink, type Staff } from "../../lib/api";
import { useSession } from "../../lib/session";
import { useData } from "../../lib/useData";
import { fmtDateTime, plural } from "../../lib/utils";
import "../cabinet/cabinet.css";
import { CopyIcon, Menu, MultiSelect, Select, Tip, useAction } from "../cabinet/ui";

const statusPill: Record<Staff["status"], { label: string; tone: "green" | "orange" | "red" }> = {
  active: { label: "Работает", tone: "green" },
  invited: { label: "Приглашён", tone: "orange" },
  disabled: { label: "Отключён", tone: "red" },
};

const inviteUrl = (token: string) => `${location.origin}/app/invite?token=${token}`;

// StaffPage — сотрудники и приглашения. Руководитель видит и приглашает
// только свою команду.
export function StaffPage() {
  const { user } = useSession();
  const staff = useData(cabinet.staff, []);
  const models = useData(api.models, []);
  const [inviting, setInviting] = useState(false);
  const [editing, setEditing] = useState<Staff | null>(null);
  const [link, setLink] = useState<({ login: string } & InviteLink) | null>(null);
  const [toggling, setToggling] = useState<Staff | null>(null);
  const [resetting, setResetting] = useState<Staff | null>(null);
  const act = useAction();
  const ids = models.data?.models.map((m) => m.id) ?? [];

  const reinvite = (s: Staff) =>
    act.run(async () => {
      const r = await cabinet.reinvite(s.id);
      setLink({ login: s.login, ...r });
      await staff.reload();
    });

  return (
    <Page
      wide
      title="Сотрудники"
      description={
        user.role === "lead"
          ? `Сотрудники команды «${user.team}». Приглашённый получает одноразовую ссылку и сам задаёт пароль; вы определяете, какие модели и пределы ему доступны.`
          : "Сотрудники с личным кабинетом. Приглашённый получает одноразовую ссылку и сам задаёт пароль; вы определяете, какие модели и пределы ему доступны."
      }
      actions={
        <Button onClick={() => setInviting(true)}>
          <UserPlus /> Пригласить
        </Button>
      }
    >
      <ErrorNote>{staff.error || act.error}</ErrorNote>
      <Card className="overflow-hidden">
        {!staff.data ? (
          !staff.error && <Loading />
        ) : staff.data.staff.length === 0 ? (
          <Empty icon={<Users />} title="Сотрудников пока нет" hint="Пригласите сотрудника: он получит ссылку, задаст пароль и сможет сам выпускать ключи в заданных пределах." action={<Button onClick={() => setInviting(true)}>Пригласить</Button>} />
        ) : (
          <div className="divide-y divide-border">
            {staff.data.staff.map((s) => {
              const st = statusPill[s.status];
              return (
                <div key={s.id} className="flex items-start gap-3 px-4 py-3.5 transition-colors hover:bg-accent/40">
                  <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-brand-tint text-13 font-medium uppercase text-brand">{(s.name || s.login).slice(0, 1)}</span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="truncate text-14 font-medium">{s.name || s.login}</span>
                      <Pill tone={st.tone}>{st.label}</Pill>
                      {s.totp_enabled && (
                        <Tip text="Вход с кодом из приложения-аутентификатора">
                          <span>
                            <Pill tone="blue">2FA</Pill>
                          </span>
                        </Tip>
                      )}
                    </div>
                    <div className="mt-0.5 text-12 text-muted-foreground">
                      {s.login}
                      {s.team && ` · ${s.team}`} · {s.keys} {plural(s.keys, "действующий ключ", "действующих ключа", "действующих ключей")} из {s.max_keys}
                      {s.max_rpm > 0 && ` · до ${s.max_rpm} запросов в минуту`}
                    </div>
                    <div className="mt-2 flex flex-wrap gap-1">{s.models.length ? s.models.map((m) => <Pill key={m}>{m}</Pill>) : <Pill tone="orange">модели не разрешены</Pill>}</div>
                  </div>
                  <Menu
                    trigger={
                      <Button variant="ghost" size="icon" aria-label={`Действия с ${s.login}`} className="text-muted-foreground">
                        <MoreHorizontal />
                      </Button>
                    }
                    items={[
                      { label: "Изменить пределы", icon: <Pencil />, onSelect: () => setEditing(s) },
                      { label: s.status === "invited" ? "Новая ссылка приглашения" : "Ссылка для сброса пароля", icon: <Link2 />, onSelect: () => reinvite(s) },
                      ...(s.totp_enabled ? [{ label: "Сбросить второй фактор", icon: <ShieldOff />, onSelect: () => setResetting(s) }] : []),
                      "separator" as const,
                      s.disabled ? { label: "Включить", icon: <UserCheck />, onSelect: () => setToggling(s) } : { label: "Отключить", icon: <UserX />, onSelect: () => setToggling(s), danger: true },
                    ]}
                  />
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Dialog open={inviting} onOpenChange={setInviting} title="Пригласить сотрудника" description="Пароль сотрудник задаст сам по одноразовой ссылке.">
        {inviting && (
          <StaffForm
            models={ids}
            teams={staff.data?.teams ?? []}
            onCancel={() => setInviting(false)}
            onDone={(l) => {
              setInviting(false);
              setLink(l);
              staff.reload();
            }}
          />
        )}
      </Dialog>
      <Dialog open={!!editing} onOpenChange={(v) => !v && setEditing(null)} title={`Пределы: ${editing?.login ?? ""}`}>
        {editing && (
          <StaffForm
            staff={editing}
            models={ids}
            teams={[]}
            onCancel={() => setEditing(null)}
            onDone={() => {
              setEditing(null);
              staff.reload();
            }}
          />
        )}
      </Dialog>
      <Dialog open={!!link} onOpenChange={(v) => !v && setLink(null)} title="Ссылка приглашения" description={`Передайте ссылку сотруднику ${link?.login ?? ""} по защищённому каналу. Она одноразовая и показывается только сейчас.`}>
        {link && (
          <div className="space-y-4">
            <div className="flex items-center gap-2 rounded-lg border border-border bg-wash py-1.5 pl-3 pr-1.5">
              <span className="min-w-0 flex-1 break-all font-mono text-12">{inviteUrl(link.invite_token)}</span>
              <CopyIcon text={inviteUrl(link.invite_token)} label="Скопировать ссылку" />
            </div>
            <p className="text-12 text-muted-foreground">Действует до {fmtDateTime(link.invite_expires_at)}. Шлюз хранит только хеш ссылки; новая ссылка отменяет прежнюю.</p>
            <div className="flex justify-end">
              <Button onClick={() => setLink(null)}>Готово</Button>
            </div>
          </div>
        )}
      </Dialog>
      <Confirm
        open={!!toggling}
        onOpenChange={(v) => !v && setToggling(null)}
        title={toggling?.disabled ? "Включить учётную запись?" : "Отключить учётную запись?"}
        body={toggling?.disabled ? `Сотрудник ${toggling.login} снова сможет входить в кабинет.` : `Сотрудник ${toggling?.login ?? ""} не сможет войти, его сеансы закроются, а все его ключи будут отозваны. Отзыв ключей необратим.`}
        confirm={toggling?.disabled ? "Включить" : "Отключить"}
        onConfirm={async () => {
          await cabinet.updateStaff(toggling!.id, { disabled: !toggling!.disabled });
          await staff.reload();
        }}
      />
      <Confirm
        open={!!resetting}
        onOpenChange={(v) => !v && setResetting(null)}
        title="Сбросить второй фактор?"
        body={`Сотрудник ${resetting?.login ?? ""} сможет войти по одному паролю и подключить приложение-аутентификатор заново. Используйте, если он потерял телефон и резервные коды.`}
        confirm="Сбросить"
        onConfirm={async () => {
          await cabinet.updateStaff(resetting!.id, { reset_totp: true });
          await staff.reload();
        }}
      />
    </Page>
  );
}

function StaffForm({ staff, models, teams, onCancel, onDone }: { staff?: Staff; models: string[]; teams: string[]; onCancel: () => void; onDone: (l: { login: string } & InviteLink) => void }) {
  const { user } = useSession();
  const lead = user.role === "lead";
  const [login, setLogin] = useState("");
  const [name, setName] = useState(staff?.name ?? "");
  const [team, setTeam] = useState(lead ? user.team : (teams[0] ?? ""));
  const [newTeam, setNewTeam] = useState(teams.length === 0);
  const [chosen, setChosen] = useState<string[]>(staff?.models ?? []);
  const [rpm, setRpm] = useState(staff ? String(staff.max_rpm || "") : "60");
  const [keys, setKeys] = useState(String(staff?.max_keys ?? 2));
  const act = useAction();

  const submit = (e: FormEvent) => {
    e.preventDefault();
    act.run(async () => {
      const limits = { models: chosen, max_rpm: Number(rpm) || 0, max_keys: Number(keys) || 0 };
      if (staff) {
        await cabinet.updateStaff(staff.id, { name: name.trim(), ...limits });
        onDone({ login: staff.login, invite_token: "", invite_expires_at: "" });
      } else {
        const r = await cabinet.invite({ login: login.trim(), name: name.trim(), team: team.trim(), ...limits });
        onDone({ login: r.user.login, invite_token: r.invite_token, invite_expires_at: r.invite_expires_at });
      }
    });
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      {!staff && (
        <Field label="Логин" hint="Латинские буквы, цифры, точка, дефис.">
          <Input autoFocus required autoCapitalize="none" spellCheck={false} value={login} onChange={(e) => setLogin(e.target.value)} placeholder="ivanov" />
        </Field>
      )}
      <Field label="Имя">
        <Input value={name} maxLength={80} onChange={(e) => setName(e.target.value)} placeholder="Иван Иванов" />
      </Field>
      {!staff &&
        (lead ? (
          <Field label="Команда" hint="Руководитель приглашает только в свою команду.">
            <Input value={user.team} disabled />
          </Field>
        ) : (
          <Field label="Команда" hint="Заявки сотрудника увидит руководитель этой команды.">
            {newTeam ? (
              <Input value={team} maxLength={64} onChange={(e) => setTeam(e.target.value)} placeholder="Название команды" />
            ) : (
              <Select
                label="Команда"
                value={team}
                onChange={(v) => {
                  if (v === "+") {
                    setNewTeam(true);
                    setTeam("");
                  } else setTeam(v);
                }}
                options={[...teams.map((t) => ({ value: t, label: t })), { value: "+", label: "Другая команда…" }]}
              />
            )}
          </Field>
        ))}
      <Field label="Разрешённые модели" hint="Ключи сотрудника открывают только эти модели. Остальные он может попросить заявкой.">
        <MultiSelect label="Разрешённые модели" value={chosen} onChange={setChosen} placeholder="Не выбрано ни одной" options={models.map((m) => ({ value: m, label: m }))} empty="Модели не подключены" />
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label="Запросов в минуту" hint="На ключ. Пусто — без предела.">
          <Input inputMode="numeric" value={rpm} onChange={(e) => setRpm(e.target.value.replace(/\D/g, ""))} />
        </Field>
        <Field label="Ключей" hint="Сколько можно выпустить самому.">
          <Input inputMode="numeric" value={keys} onChange={(e) => setKeys(e.target.value.replace(/\D/g, ""))} />
        </Field>
      </div>
      <ErrorNote>{act.error}</ErrorNote>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onCancel}>
          Отмена
        </Button>
        <Button type="submit" busy={act.busy} disabled={!staff && !login.trim()}>
          {staff ? "Сохранить" : "Пригласить"}
        </Button>
      </div>
    </form>
  );
}
