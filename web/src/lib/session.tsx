import { createContext, useContext, type ReactNode } from "react";
import type { Permission, Role, Session } from "./api";

const Ctx = createContext<Session | null>(null);

export const SessionProvider = Ctx.Provider;

export const roleLabel: Record<Role, string> = {
  admin: "Администратор",
  security: "Офицер безопасности",
  lead: "Руководитель команды",
  viewer: "Наблюдатель",
  developer: "Сотрудник",
};

export const roleHint: Record<Role, string> = {
  admin: "Полный доступ: модели, политика, ключи, бюджеты, пользователи.",
  security: "Меняет политику, отзывает любые ключи, видит действия в панели. Модели, бюджеты и пользователи не меняет.",
  lead: "Видит журнал и расходы только своей команды, выпускает и отзывает её ключи, задаёт им бюджеты.",
  viewer: "Только просмотр журнала, расходов и настроек.",
  developer: "Личный кабинет: свои ключи, запросы, расход и заявки. Учётную запись создают приглашением в разделе «Сотрудники».",
};

// useSession возвращает текущего пользователя панели и проверку его прав.
// Права приходят от шлюза: панель по ним только скрывает то, что шлюз всё равно запретит.
export function useSession() {
  const s = useContext(Ctx);
  if (!s) throw new Error("нет сеанса");
  return { ...s, can: (p: Permission) => s.permissions.includes(p) };
}

export function Can({ perm, children }: { perm: Permission; children: ReactNode }) {
  return useSession().can(perm) ? <>{children}</> : null;
}
