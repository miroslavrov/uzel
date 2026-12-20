import { useState, type FormEvent } from "react";
import { Logo } from "../components/Shell";
import { Button, ErrorNote, Field, Input } from "../components/ui";
import { api, ApiError, auth } from "../lib/api";

export function Login({ onLogin }: { onLogin: (mode: string) => void }) {
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const me = await api.me(token.trim());
      auth.set(token.trim());
      onLogin(me.mode);
    } catch (err) {
      setError(err instanceof ApiError && err.status === 401 ? "Токен не подошёл." : err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex min-h-full items-center justify-center bg-wash px-4 py-10">
      <div className="rise w-full max-w-[360px]">
        <div className="mb-6 flex flex-col items-center text-center">
          <Logo className="mb-4 size-10" />
          <h1 className="text-18 font-medium">Узел</h1>
          <p className="mt-1 text-13 text-muted-foreground">Шлюз к языковым моделям: контроль данных, доступ и учёт</p>
        </div>
        <form onSubmit={submit} className="space-y-4 rounded-xl border border-border bg-card p-5 shadow-l1">
          <Field label="Токен администратора" hint="Задаётся переменной UZEL_ADMIN_TOKEN при запуске шлюза.">
            <Input type="password" autoFocus autoComplete="current-password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="Введите токен" />
          </Field>
          <ErrorNote>{error}</ErrorNote>
          <Button type="submit" busy={busy} disabled={!token.trim()} className="w-full">
            Войти
          </Button>
        </form>
      </div>
    </div>
  );
}
