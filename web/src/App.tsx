import { useEffect, useState } from "react";
import { Navigate, Route, Routes } from "react-router-dom";
import { Shell } from "./components/Shell";
import { Spinner as Loading } from "./components/kit";
import { auth, type Session } from "./lib/api";
import { SessionProvider } from "./lib/session";
import { Budgets } from "./pages/Budgets";
import { Journal } from "./pages/Journal";
import { Keys } from "./pages/Keys";
import { Models } from "./pages/Models";
import { Overview } from "./pages/Overview";
import { Playground } from "./pages/Playground";
import { PolicyPage } from "./pages/Policy";
import { Audit, Users } from "./pages/Users";
import { Alerts } from "./pages/analytics/Alerts";
import { Analytics } from "./pages/analytics/Analytics";
import { CabinetGate, cabinetRoutes } from "./pages/cabinet/routes";
import { Invite, inviteToken, SignIn } from "./pages/cabinet/SignIn";

type State = { state: "checking" } | { state: "out" } | { state: "in"; session: Session };

export function App() {
  const [s, setS] = useState<State>({ state: "checking" });

  useEffect(() => {
    auth.onUnauthorized(() => setS({ state: "out" }));
    // Роль изменили во время сеанса: панель перечитывает права и перестаёт показывать лишнее.
    auth.onForbidden(() => auth.me().then((session) => session && setS({ state: "in", session })));
    // Сеанс восстанавливается по cookie обновления: токен доступа после перезагрузки страницы не сохраняется.
    auth.refresh().then((session) => setS(session ? { state: "in", session } : { state: "out" }));
  }, []);

  // Одноразовая ссылка приглашения открывается без входа.
  if (inviteToken()) return <Invite />;
  if (s.state === "checking") {
    return (
      <div className="flex h-full items-center justify-center">
        <Loading />
      </div>
    );
  }
  if (s.state === "out") {
    return <SignIn onLogin={(session) => setS({ state: "in", session })} />;
  }
  const logout = async () => {
    await auth.logout();
    setS({ state: "out" });
  };
  return (
    <SessionProvider value={s.session}>
      <Shell onLogout={logout}>
        <CabinetGate>
        <Routes>
          {cabinetRoutes(s.session)}
          <Route path="/" element={<Overview />} />
          <Route path="/journal" element={<Journal />} />
          {s.session.permissions.includes("analytics.read") && <Route path="/analytics" element={<Analytics />} />}
          {s.session.permissions.includes("alerts.read") && <Route path="/alerts" element={<Alerts />} />}
          <Route path="/keys" element={<Keys />} />
          <Route path="/budgets" element={<Budgets />} />
          <Route path="/policy" element={<PolicyPage />} />
          <Route path="/models" element={<Models />} />
          {s.session.permissions.includes("check.run") && <Route path="/playground" element={<Playground />} />}
          {s.session.permissions.includes("users.manage") && <Route path="/users" element={<Users />} />}
          {s.session.permissions.includes("audit.read") && <Route path="/audit" element={<Audit />} />}
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
        </CabinetGate>
      </Shell>
    </SessionProvider>
  );
}
