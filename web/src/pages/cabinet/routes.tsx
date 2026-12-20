// Разделы кабинета, заявок и защиты ответов: маршруты, пункты меню и
// проверка обязательных требований входа. Общие файлы панели подключают
// отсюда по одной строке.
import { Bell, Database, FileCheck2, Gauge, Inbox, KeyRound, ListChecks, UserCog, UserPlus } from "lucide-react";
import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Navigate, Route } from "react-router-dom";
import { cabinet, type Permission, type Session } from "../../lib/api";
import { ClaimQueue } from "../requests/Queue";
import { StaffPage } from "../requests/Staff";
import { CabinetClaims } from "./Claims";
import { CabinetHome } from "./Home";
import { CabinetKeys } from "./Keys";
import { NoticeCenter } from "./Notices";
import { CabinetProfile } from "./Profile";
import { ProtectionPage } from "./Protection";
import { CabinetRequests } from "./Requests";

type Nav = { to: string; label: string; icon: typeof Bell; end?: boolean; perm?: Permission };

// Права прежних разделов панели: сотруднику без этих прав они не показываются.
const basePerm: Record<string, Permission> = {
  "/": "overview.read",
  "/journal": "journal.read",
  "/keys": "keys.read",
  "/budgets": "budgets.read",
  "/policy": "policy.read",
  "/models": "models.read",
};

const own: Nav[] = [
  { to: "/cabinet", label: "Кабинет", icon: Gauge, end: true, perm: "cabinet.use" },
  { to: "/cabinet/keys", label: "Мои ключи", icon: KeyRound, perm: "cabinet.use" },
  { to: "/cabinet/requests", label: "Мои запросы", icon: ListChecks, perm: "cabinet.use" },
  { to: "/cabinet/claims", label: "Заявки", icon: FileCheck2, perm: "cabinet.use" },
];
const shared: Nav[] = [
  { to: "/claims", label: "Заявки", icon: Inbox, perm: "claims.decide" },
  { to: "/staff", label: "Сотрудники", icon: UserPlus, perm: "staff.invite" },
  { to: "/protection", label: "Кэш и ответы", icon: Database, perm: "policy.read" },
  { to: "/cabinet/notices", label: "Уведомления", icon: Bell },
  { to: "/cabinet/profile", label: "Профиль", icon: UserCog },
];

// extendNav дополняет меню панели разделами кабинета.
export function extendNav(nav: Nav[], groups: { label: string; paths: string[] }[]) {
  for (const n of nav) n.perm ??= basePerm[n.to];
  nav.unshift(...own);
  nav.push(...shared);
  const add = (label: string, ...paths: string[]) => groups.find((g) => g.label === label)?.paths.push(...paths);
  add("Доступ", "/claims", "/staff");
  add("Защита данных", "/protection");
  groups.unshift({ label: "Личный кабинет", paths: own.map((n) => n.to) });
  groups.splice(groups.length - 1, 0, { label: "Учётная запись", paths: ["/cabinet/notices", "/cabinet/profile"] });
}

// cabinetRoutes — маршруты кабинета для списка маршрутов панели.
export function cabinetRoutes(s: Session) {
  const can = (p: Permission) => s.permissions.includes(p);
  return (
    <>
      {can("cabinet.use") && (
        <>
          {!can("overview.read") && <Route path="/" element={<Navigate to="/cabinet" replace />} />}
          <Route path="/cabinet" element={<CabinetHome />} />
          <Route path="/cabinet/keys" element={<CabinetKeys />} />
          <Route path="/cabinet/requests" element={<CabinetRequests />} />
          <Route path="/cabinet/claims" element={<CabinetClaims />} />
        </>
      )}
      <Route path="/cabinet/profile" element={<CabinetProfile />} />
      <Route path="/cabinet/notices" element={<NoticeCenter />} />
      {can("claims.decide") && <Route path="/claims" element={<ClaimQueue />} />}
      {can("staff.invite") && <Route path="/staff" element={<StaffPage />} />}
      {can("policy.read") && <Route path="/protection" element={<ProtectionPage />} />}
    </>
  );
}

// CabinetGate не пускает в разделы, пока пользователь не сменил временный
// пароль и не включил обязательный для роли второй фактор. Шлюз в это время
// отвечает отказом на остальные адреса; панель показывает, что нужно сделать.
export function CabinetGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<"checking" | "open" | "closed">("checking");
  const check = useCallback(() => {
    cabinet.profile().then(
      (p) => setState(p.profile.must_change || (p.totp_required && !p.profile.totp_enabled) ? "closed" : "open"),
      () => setState("open"),
    );
  }, []);
  useEffect(check, [check]);
  return <>{state === "checking" ? null : state === "closed" ? <CabinetProfile onChanged={check} /> : children}</>;
}
