import { useEffect, useState } from "react";
import { Navigate, Route, Routes } from "react-router-dom";
import { Shell } from "./components/Shell";
import { Loading } from "./components/ui";
import { api, auth } from "./lib/api";
import { Budgets } from "./pages/Budgets";
import { Journal } from "./pages/Journal";
import { Keys } from "./pages/Keys";
import { Login } from "./pages/Login";
import { Models } from "./pages/Models";
import { Overview } from "./pages/Overview";
import { PolicyPage } from "./pages/Policy";

type Session = { state: "checking" } | { state: "out" } | { state: "in"; mode: string };

export function App() {
  const [session, setSession] = useState<Session>(() => (auth.get() ? { state: "checking" } : { state: "out" }));

  useEffect(() => {
    auth.onUnauthorized(() => {
      auth.clear();
      setSession({ state: "out" });
    });
    const token = auth.get();
    if (!token) return;
    api
      .me(token)
      .then((me) => setSession({ state: "in", mode: me.mode }))
      .catch(() => {
        auth.clear();
        setSession({ state: "out" });
      });
  }, []);

  if (session.state === "checking") {
    return (
      <div className="flex h-full items-center justify-center">
        <Loading />
      </div>
    );
  }
  if (session.state === "out") {
    return <Login onLogin={(mode) => setSession({ state: "in", mode })} />;
  }
  const logout = () => {
    auth.clear();
    setSession({ state: "out" });
  };
  return (
    <Shell mode={session.mode} onLogout={logout}>
      <Routes>
        <Route path="/" element={<Overview />} />
        <Route path="/journal" element={<Journal />} />
        <Route path="/keys" element={<Keys />} />
        <Route path="/budgets" element={<Budgets />} />
        <Route path="/policy" element={<PolicyPage />} />
        <Route path="/models" element={<Models />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Shell>
  );
}
