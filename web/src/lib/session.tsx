import { createContext, useContext, type ReactNode } from "react";
import type { Session } from "./api";

const Ctx = createContext<Session | null>(null);

export const SessionProvider = Ctx.Provider;

// useSession возвращает текущего пользователя панели.
export function useSession() {
  const s = useContext(Ctx);
  if (!s) throw new Error("нет сеанса");
  return { ...s, admin: s.user.role === "admin" };
}

// AdminOnly показывает содержимое только администратору: наблюдатель видит
// данные, но не видит действий, которые шлюз ему всё равно запретит.
export function AdminOnly({ children }: { children: ReactNode }) {
  return useSession().admin ? <>{children}</> : null;
}
