import { useState, type FormEvent } from "react";
import { Logo } from "../components/Shell";
import { Button, ErrorNote, Field, Input } from "../components/ui";
import { auth, type Session } from "../lib/api";

export function Login({ onLogin }: { onLogin: (s: Session) => void }) {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      onLogin(await auth.login(login.trim(), password));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex min-h-full items-center justify-center bg-wash px-4 py-10">
      <div className="rise w-full max-w-[360px]">
        <div className="mb-6 flex flex-col items-center text-center">
          <Logo className="mb-4 size-10" />
          <h1 className="text-18 font-medium">Вход в панель</h1>
          <p className="mt-1 text-13 text-muted-foreground">Узел — шлюз к языковым моделям: контроль данных, доступ и учёт</p>
        </div>
        <form onSubmit={submit} className="space-y-4 rounded-xl border border-border bg-card p-5 shadow-l1">
          <Field label="Логин">
            <Input autoFocus autoComplete="username" autoCapitalize="none" spellCheck={false} value={login} onChange={(e) => setLogin(e.target.value)} placeholder="admin" />
          </Field>
          <Field label="Пароль">
            <Input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </Field>
          <ErrorNote>{error}</ErrorNote>
          <Button type="submit" busy={busy} disabled={!login.trim() || !password} className="w-full">
            Войти
          </Button>
        </form>
        <p className="mt-4 text-center text-12 text-muted-foreground">Учётную запись выдаёт администратор шлюза.</p>
      </div>
    </div>
  );
}
