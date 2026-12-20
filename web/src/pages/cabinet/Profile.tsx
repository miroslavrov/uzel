import { KeySquare, Laptop, ShieldAlert, ShieldCheck, Smartphone } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button, Card, ConfirmDialog as Confirm, Dialog, ErrorNote, Field, Input, Page, Pill, Row, Section } from "../../components/kit";
import { Loading } from "./ui";
import { api, cabinet, type LoginSession, type ProfileView } from "../../lib/api";
import { roleLabel } from "../../lib/session";
import { useData } from "../../lib/useData";
import { fmtDate, fmtDateTime } from "../../lib/utils";
import "./cabinet.css";
import { CopyIcon, copyText, useAction } from "./ui";

// Profile — профиль и безопасность: пароль, второй фактор, сеансы входа.
// onChanged сообщает оболочке, что требование (смена пароля, второй фактор) выполнено.
export function CabinetProfile({ onChanged }: { onChanged?: () => void }) {
  const profile = useData(cabinet.profile, []);
  const sessions = useData(cabinet.sessions, []);
  const [password, setPassword] = useState(false);
  const [setup, setSetup] = useState(false);
  const [confirm, setConfirm] = useState<"disable" | "backup" | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [ending, setEnding] = useState<LoginSession | null>(null);

  const reload = () => {
    profile.reload();
    sessions.reload();
    onChanged?.();
  };
  const p = profile.data;

  return (
    <Page title="Профиль и безопасность" description="Пароль, второй фактор входа и устройства, с которых открыт ваш кабинет.">
      <ErrorNote>{profile.error || sessions.error}</ErrorNote>
      {!p ? (
        !profile.error && <Loading />
      ) : (
        <>
          <Notices p={p} />
          <Section title="Учётная запись">
            <Card className="flex items-center gap-4 p-4">
              <span className="flex size-11 shrink-0 items-center justify-center rounded-full bg-brand-tint text-18 font-medium uppercase text-brand">{(p.user.name || p.user.login).slice(0, 1)}</span>
              <div className="min-w-0">
                <div className="truncate text-14 font-medium">{p.user.name || p.user.login}</div>
                <div className="truncate text-13 text-muted-foreground">
                  {p.user.login} · {roleLabel[p.user.role].toLowerCase()}
                  {p.user.team && ` · команда ${p.user.team}`}
                </div>
              </div>
            </Card>
          </Section>

          <Section title="Вход">
            <Card className="divide-y divide-border">
              <Row label="Пароль" hint={p.profile.must_change ? "Пароль временный: его нужно сменить." : p.profile.password_at ? `Изменён ${fmtDate(p.profile.password_at)}` : "Не менялся"}>
                <Button variant={p.profile.must_change ? "default" : "outline"} onClick={() => setPassword(true)}>
                  <KeySquare /> Сменить пароль
                </Button>
              </Row>
              <Row
                label={
                  <span className="flex flex-wrap items-center gap-2">
                    Второй фактор {p.profile.totp_enabled ? <Pill tone="green">Включён</Pill> : p.totp_required ? <Pill tone="red">Обязателен для вашей роли</Pill> : <Pill>Выключен</Pill>}
                  </span>
                }
                hint={
                  p.profile.totp_enabled
                    ? `При входе нужен код из приложения-аутентификатора. Резервных кодов осталось: ${p.backup_codes_left}.`
                    : "Код из приложения-аутентификатора при входе защищает учётную запись, даже если пароль стал известен."
                }
              >
                {p.profile.totp_enabled ? (
                  <>
                    <Button variant="outline" onClick={() => setConfirm("backup")}>
                      Новые резервные коды
                    </Button>
                    {!p.totp_required && (
                      <Button variant="danger-outline" onClick={() => setConfirm("disable")}>
                        Отключить
                      </Button>
                    )}
                  </>
                ) : (
                  <Button variant={p.totp_required ? "default" : "outline"} onClick={() => setSetup(true)}>
                    <ShieldCheck /> Включить
                  </Button>
                )}
              </Row>
            </Card>
          </Section>

          <Section title="Сеансы входа" description="Устройства, на которых открыт кабинет. Незнакомый сеанс завершите и смените пароль.">
            <Card className="divide-y divide-border overflow-hidden">
              {!sessions.data ? (
                <Loading />
              ) : (
                sessions.data.map((s) => {
                  const d = device(s.agent);
                  return (
                    <div key={s.id} className="flex items-center gap-3 px-4 py-3 transition-colors hover:bg-accent/40">
                      <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-accent text-muted-foreground">{d.mobile ? <Smartphone className="size-4" /> : <Laptop className="size-4" />}</span>
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2 text-13">
                          <span className="truncate font-medium">{d.name}</span>
                          {s.current && <Pill tone="green">Этот сеанс</Pill>}
                        </div>
                        <div className="text-12 text-muted-foreground">
                          {s.ip || "адрес неизвестен"} · вход {fmtDateTime(s.started_at)} · активность {fmtDateTime(s.seen_at)}
                        </div>
                      </div>
                      {!s.current && (
                        <Button variant="outline" onClick={() => setEnding(s)}>
                          Завершить
                        </Button>
                      )}
                    </div>
                  );
                })
              )}
            </Card>
          </Section>
        </>
      )}

      <Dialog open={password} onOpenChange={setPassword} title="Смена пароля" description="После смены пароля остальные ваши сеансы закроются.">
        {password && p && (
          <PasswordForm
            rules={p.password_rules}
            onDone={() => {
              setPassword(false);
              reload();
            }}
          />
        )}
      </Dialog>
      <Dialog open={setup} onOpenChange={setSetup} title="Второй фактор входа">
        {setup && (
          <TotpSetup
            onDone={(c) => {
              setSetup(false);
              setCodes(c);
              reload();
            }}
          />
        )}
      </Dialog>
      <Dialog
        open={!!confirm}
        onOpenChange={(v) => !v && setConfirm(null)}
        title={confirm === "disable" ? "Отключить второй фактор" : "Новые резервные коды"}
        description={confirm === "disable" ? "Вход останется только по паролю." : "Прежние резервные коды перестанут действовать."}
      >
        {confirm && (
          <TotpConfirm
            mode={confirm}
            onDone={(c) => {
              setConfirm(null);
              if (c) setCodes(c);
              reload();
            }}
          />
        )}
      </Dialog>
      <Dialog open={!!codes} onOpenChange={(v) => !v && setCodes(null)} title="Резервные коды" description="Сохраните коды в надёжном месте. Каждый подходит один раз — на случай, если телефон недоступен. Повторно шлюз их не покажет.">
        {codes && (
          <div className="space-y-4">
            <div className="grid grid-cols-2 gap-2 rounded-lg border border-border bg-wash p-3 font-mono text-13">
              {codes.map((c) => (
                <span key={c} className="text-center tabular-nums">
                  {c}
                </span>
              ))}
            </div>
            <div className="flex justify-end gap-2">
              <Button variant="outline" onClick={() => copyText(codes.join("\n"))}>
                Скопировать
              </Button>
              <Button onClick={() => setCodes(null)}>Я сохранил коды</Button>
            </div>
          </div>
        )}
      </Dialog>
      <Confirm
        open={!!ending}
        onOpenChange={(v) => !v && setEnding(null)}
        title="Завершить сеанс?"
        body={`На устройстве «${ending ? device(ending.agent).name : ""}» потребуется войти заново.`}
        confirm="Завершить"
        onConfirm={async () => {
          await cabinet.endSession(ending!.id);
          await sessions.reload();
        }}
      />
    </Page>
  );
}

function Notices({ p }: { p: ProfileView }) {
  const list = [p.profile.must_change && "Пароль временный. Пока вы его не смените, остальные разделы закрыты.", !p.profile.totp_enabled && p.totp_required && "Для вашей роли обязателен второй фактор входа. Пока он не включён, остальные разделы закрыты."].filter(Boolean);
  if (!list.length) return null;
  return (
    <div className="space-y-2">
      {list.map((t, i) => (
        <div key={i} className="flex items-start gap-2.5 rounded-lg bg-waiting/10 px-3 py-2.5 text-13">
          <ShieldAlert className="mt-0.5 size-4 shrink-0 text-waiting" />
          {t}
        </div>
      ))}
    </div>
  );
}

// Устройство по строке User-Agent: браузер и система.
function device(agent: string) {
  const browser = /Edg\//.test(agent) ? "Edge" : /YaBrowser/.test(agent) ? "Яндекс Браузер" : /Firefox\//.test(agent) ? "Firefox" : /Chrome\//.test(agent) ? "Chrome" : /Safari\//.test(agent) ? "Safari" : "";
  const os = /Windows/.test(agent) ? "Windows" : /Android/.test(agent) ? "Android" : /iPhone|iPad/.test(agent) ? "iOS" : /Mac OS X/.test(agent) ? "macOS" : /Linux/.test(agent) ? "Linux" : "";
  return { name: [browser, os].filter(Boolean).join(", ") || agent || "Неизвестное устройство", mobile: /Android|iPhone|Mobile/.test(agent) };
}

export function PasswordForm({ rules, onDone }: { rules: string[]; onDone: () => void }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const act = useAction();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (next !== again) return act.setError("Новый пароль и его повтор не совпадают.");
    act.run(async () => {
      await api.changePassword(current, next);
      onDone();
    });
  };
  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label="Текущий пароль">
        <Input type="password" required autoFocus autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
      </Field>
      <Field label="Новый пароль">
        <Input type="password" required minLength={10} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
      </Field>
      <Field label="Новый пароль ещё раз">
        <Input type="password" required autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
      </Field>
      <PasswordRules rules={rules} />
      <ErrorNote>{act.error}</ErrorNote>
      <div className="flex justify-end">
        <Button type="submit" busy={act.busy} disabled={!current || !next || !again}>
          Сменить пароль
        </Button>
      </div>
    </form>
  );
}

export function PasswordRules({ rules }: { rules: string[] }) {
  return (
    <ul className="space-y-1 rounded-lg bg-wash px-3 py-2 text-12 text-muted-foreground">
      {rules.map((r) => (
        <li key={r} className="flex gap-2">
          <span>·</span>
          {r}
        </li>
      ))}
    </ul>
  );
}

function TotpSetup({ onDone }: { onDone: (codes: string[]) => void }) {
  const setup = useData(cabinet.totpSetup, []);
  const [code, setCode] = useState("");
  const act = useAction();
  if (!setup.data) return setup.error ? <ErrorNote>{setup.error}</ErrorNote> : <Loading />;
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        act.run(async () => onDone((await cabinet.totpEnable(code)).backup_codes));
      }}
    >
      <ol className="space-y-4 text-13">
        <li>
          <div className="font-medium">1. Отсканируйте код приложением-аутентификатором</div>
          <p className="mt-0.5 text-muted-foreground">Подойдёт любое приложение с поддержкой TOTP: Яндекс Ключ, Google Authenticator, Aegis.</p>
          {/* QR-код шлюз рисует сам: секрет не уходит сторонним службам. */}
          <img alt="QR-код для приложения-аутентификатора" src={`data:image/svg+xml;utf8,${encodeURIComponent(setup.data.qr)}`} className="mx-auto mt-3 size-44 rounded-lg border border-border bg-white p-2" />
          <div className="mt-3 flex items-center gap-2 rounded-lg border border-border bg-wash py-1 pl-3 pr-1">
            <span className="min-w-0 flex-1 break-all font-mono text-12">{setup.data.secret.replace(/(.{4})/g, "$1 ").trim()}</span>
            <CopyIcon text={setup.data.secret} label="Скопировать секрет" />
          </div>
          <p className="mt-1 text-12 text-muted-foreground">Если камеры нет, введите этот секрет в приложении вручную.</p>
        </li>
        <li>
          <div className="mb-1.5 font-medium">2. Введите код из приложения</div>
          <CodeInput value={code} onChange={setCode} />
        </li>
      </ol>
      <ErrorNote>{act.error}</ErrorNote>
      <div className="flex justify-end">
        <Button type="submit" busy={act.busy} disabled={code.length !== 6}>
          Включить
        </Button>
      </div>
    </form>
  );
}

export function CodeInput({ value, onChange, backup }: { value: string; onChange: (v: string) => void; backup?: boolean }) {
  return (
    <Input
      autoFocus
      inputMode={backup ? "text" : "numeric"}
      autoComplete="one-time-code"
      maxLength={backup ? 16 : 6}
      value={value}
      onChange={(e) => onChange(backup ? e.target.value.trim() : e.target.value.replace(/\D/g, ""))}
      placeholder={backup ? "код из приложения или резервный" : "000000"}
      className={backup ? "font-mono" : "text-center font-mono text-18 tracking-[0.4em] touch:text-18"}
    />
  );
}

function TotpConfirm({ mode, onDone }: { mode: "disable" | "backup"; onDone: (codes?: string[]) => void }) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const act = useAction();
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        act.run(async () => {
          if (mode === "disable") {
            await cabinet.totpDisable(password, code);
            onDone();
          } else onDone((await cabinet.totpBackup(password, code)).backup_codes);
        });
      }}
    >
      <Field label="Пароль">
        <Input type="password" required autoFocus autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
      </Field>
      <Field label="Код" hint="Шесть цифр из приложения или резервный код.">
        <Input autoComplete="one-time-code" required value={code} onChange={(e) => setCode(e.target.value.trim())} className="font-mono" />
      </Field>
      <ErrorNote>{act.error}</ErrorNote>
      <div className="flex justify-end">
        <Button type="submit" variant={mode === "disable" ? "danger" : "default"} busy={act.busy} disabled={!password || !code}>
          {mode === "disable" ? "Отключить" : "Выпустить коды"}
        </Button>
      </div>
    </form>
  );
}
