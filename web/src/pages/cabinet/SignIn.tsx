import { ArrowLeft, CircleCheck } from "lucide-react";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Logo } from "../../components/Shell";
import { Button, ErrorNote, Field, Input } from "../../components/kit";
import { Loading } from "./ui";
import { cabinet, CodedError, signIn, type Session } from "../../lib/api";
import "./cabinet.css";
import { CodeInput, PasswordRules } from "./Profile";
import { useAction } from "./ui";

function Frame({ title, hint, children, footer }: { title: string; hint: ReactNode; children: ReactNode; footer?: ReactNode }) {
  return (
    <div className="flex min-h-full items-center justify-center bg-wash px-4 py-10">
      <div className="rise w-full max-w-[360px]">
        <div className="mb-6 flex flex-col items-center text-center">
          <Logo className="mb-4 size-10" />
          <h1 className="text-18 font-medium">{title}</h1>
          <p className="mt-1 text-13 text-muted-foreground">{hint}</p>
        </div>
        {children}
        {footer && <p className="mt-4 text-center text-12 text-muted-foreground">{footer}</p>}
      </div>
    </div>
  );
}

// SignIn — вход в панель: логин и пароль, затем код второго фактора, если он включён.
export function SignIn({ onLogin }: { onLogin: (s: Session) => void }) {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [step, setStep] = useState<"password" | "code">("password");
  const [backup, setBackup] = useState(false);
  const act = useAction();

  const submit = (e: FormEvent) => {
    e.preventDefault();
    act.run(async () => {
      try {
        onLogin(await signIn(login.trim(), password, step === "code" ? code : ""));
      } catch (err) {
        if (err instanceof CodedError && err.code === "totp_required" && step === "password") {
          setStep("code");
          return;
        }
        throw err;
      }
    });
  };

  if (step === "code") {
    return (
      <Frame title="Код подтверждения" hint={backup ? "Введите один из резервных кодов. Каждый код действует один раз." : "Введите шесть цифр из приложения-аутентификатора."}>
        <form onSubmit={submit} className="space-y-4 rounded-xl border border-border bg-card p-5 shadow-l1">
          <CodeInput key={String(backup)} value={code} onChange={setCode} backup={backup} />
          <ErrorNote>{act.error}</ErrorNote>
          <Button type="submit" busy={act.busy} disabled={backup ? code.length < 6 : code.length !== 6} className="w-full">
            Войти
          </Button>
          <div className="flex items-center justify-between text-12">
            <button
              type="button"
              className="inline-flex items-center gap-1 text-muted-foreground hover:text-foreground"
              onClick={() => {
                setStep("password");
                setCode("");
                act.setError("");
              }}
            >
              <ArrowLeft className="size-3" /> Назад
            </button>
            <button
              type="button"
              className="text-brand hover:underline"
              onClick={() => {
                setBackup(!backup);
                setCode("");
              }}
            >
              {backup ? "Код из приложения" : "Резервный код"}
            </button>
          </div>
        </form>
      </Frame>
    );
  }

  return (
    <Frame title="Вход в панель" hint="Узел — шлюз к языковым моделям: контроль данных, доступ и учёт" footer="Учётную запись выдаёт администратор или руководитель команды.">
      <form onSubmit={submit} className="space-y-4 rounded-xl border border-border bg-card p-5 shadow-l1">
        <Field label="Логин">
          <Input autoFocus autoComplete="username" autoCapitalize="none" spellCheck={false} value={login} onChange={(e) => setLogin(e.target.value)} placeholder="ivanov" />
        </Field>
        <Field label="Пароль">
          <Input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <ErrorNote>{act.error}</ErrorNote>
        <Button type="submit" busy={act.busy} disabled={!login.trim() || !password} className="w-full">
          Войти
        </Button>
      </form>
    </Frame>
  );
}

// Токен приглашения приходит в адресе /app/invite?token=…
export const inviteToken = () => (/\/invite\/?$/.test(location.pathname) ? (new URLSearchParams(location.search).get("token") ?? "") : "");

// Invite — страница одноразовой ссылки: сотрудник сам задаёт пароль.
export function Invite() {
  const token = inviteToken();
  const [info, setInfo] = useState<Awaited<ReturnType<typeof cabinet.inviteCheck>> | null>(null);
  const [bad, setBad] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [done, setDone] = useState(false);
  const act = useAction();

  useEffect(() => {
    cabinet.inviteCheck(token).then(setInfo, (e) => setBad(e instanceof Error ? e.message : String(e)));
    // Токен убирается из адресной строки, чтобы не остаться в истории браузера.
    history.replaceState(null, "", location.pathname);
  }, [token]);

  const toLogin = () => location.assign("/app/");

  if (done) {
    return (
      <Frame title="Пароль задан" hint="Теперь войдите в кабинет со своим логином и новым паролем.">
        <div className="space-y-4 rounded-xl border border-border bg-card p-5 text-center shadow-l1">
          <CircleCheck className="mx-auto size-8 text-success" />
          <Button className="w-full" onClick={toLogin}>
            Перейти ко входу
          </Button>
        </div>
      </Frame>
    );
  }
  if (bad) {
    return (
      <Frame title="Ссылка не действует" hint="Приглашение одноразовое и ограничено по времени.">
        <div className="space-y-4 rounded-xl border border-border bg-card p-5 shadow-l1">
          <ErrorNote>{bad[0].toUpperCase() + bad.slice(1)}</ErrorNote>
          <Button variant="outline" className="w-full" onClick={toLogin}>
            Перейти ко входу
          </Button>
        </div>
      </Frame>
    );
  }
  if (!info) {
    return (
      <div className="flex h-full items-center justify-center">
        <Loading />
      </div>
    );
  }
  return (
    <Frame
      title={`Здравствуйте${info.name ? `, ${info.name}` : ""}`}
      hint={
        <>
          Вас пригласили в «Узел»{info.team && ` в команду «${info.team}»`}. Ваш логин — <span className="font-mono text-foreground">{info.login}</span>. Задайте пароль.
        </>
      }
    >
      <form
        className="space-y-4 rounded-xl border border-border bg-card p-5 shadow-l1"
        onSubmit={(e) => {
          e.preventDefault();
          if (password !== again) return act.setError("Пароль и его повтор не совпадают.");
          act.run(async () => {
            await cabinet.inviteAccept(token, password);
            setDone(true);
          });
        }}
      >
        <Field label="Пароль">
          <Input type="password" autoFocus required minLength={10} autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Field label="Пароль ещё раз">
          <Input type="password" required autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
        </Field>
        <PasswordRules rules={info.password_rules} />
        <ErrorNote>{act.error}</ErrorNote>
        <Button type="submit" busy={act.busy} disabled={!password || !again} className="w-full">
          Задать пароль
        </Button>
      </form>
    </Frame>
  );
}
