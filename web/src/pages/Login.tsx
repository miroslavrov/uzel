import { ShieldCheck } from "lucide-react";
import { useState } from "react";
import { Button, ErrorNote, Field, Input, PasswordInput, motion, rules, useZodForm, z } from "../components/kit";
import { Logo } from "../components/Shell";
import { auth, type Session } from "../lib/api";

const schema = z.object({
  login: rules.required("Введите логин"),
  password: z.string().min(1, "Введите пароль"),
});

export function Login({ onLogin }: { onLogin: (s: Session) => void }) {
  const form = useZodForm(schema, { login: "", password: "" });
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;

  const submit = form.handleSubmit(async (v) => {
    setError("");
    try {
      onLogin(await auth.login(v.login.trim(), v.password));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  });

  return (
    <div className="relative flex min-h-full items-center justify-center overflow-hidden bg-wash px-4 py-10">
      <div aria-hidden className="pointer-events-none absolute inset-0 [background:radial-gradient(600px_circle_at_50%_-10%,var(--brand-tint),transparent_70%)]" />
      <motion.div className="relative w-full max-w-[380px]" initial={{ opacity: 0, y: 16 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: [0.23, 1, 0.32, 1] }}>
        <div className="mb-6 flex flex-col items-center text-center">
          <motion.div initial={{ scale: 0.8, opacity: 0 }} animate={{ scale: 1, opacity: 1 }} transition={{ duration: 0.4, delay: 0.05 }}>
            <Logo className="mb-4 size-11" />
          </motion.div>
          <h1 className="text-18 font-semibold tracking-tight">Вход в панель</h1>
          <p className="mt-1 text-13 text-muted-foreground">Узел — шлюз к языковым моделям: контроль данных, доступ и учёт</p>
        </div>
        <form onSubmit={submit} noValidate className="space-y-4 rounded-2xl border border-border bg-card p-6 shadow-l3">
          <Field label="Логин" error={errors.login?.message}>
            <Input autoFocus autoComplete="username" autoCapitalize="none" spellCheck={false} placeholder="admin" invalid={!!errors.login} {...form.register("login")} />
          </Field>
          <Field label="Пароль" error={errors.password?.message}>
            <PasswordInput autoComplete="current-password" invalid={!!errors.password} {...form.register("password")} />
          </Field>
          <ErrorNote>{error}</ErrorNote>
          <Button type="submit" size="lg" busy={isSubmitting} className="w-full">
            Войти
          </Button>
        </form>
        <p className="mt-4 flex items-center justify-center gap-1.5 text-center text-12 text-muted-foreground">
          <ShieldCheck className="size-3.5" /> Учётную запись выдаёт администратор шлюза.
        </p>
      </motion.div>
    </div>
  );
}
