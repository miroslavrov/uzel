import "@fontsource-variable/inter";
import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import { MotionRoot } from "./components/kit/motion";
import { Toaster } from "./components/kit/toast";
import "./index.css";

// Главная страница открыта всем, панель живёт на /app. Они загружаются
// раздельно: посетителю главной код панели не нужен.
const Landing = lazy(() => import("./pages/Landing").then((m) => ({ default: m.Landing })));
const App = lazy(() => import("./App").then((m) => ({ default: m.App })));

const panel = /^\/app(\/|$)/.test(location.pathname);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <MotionRoot>
    <Toaster />
    <Suspense fallback={null}>
      {panel ? (
        <BrowserRouter basename="/app">
          <App />
        </BrowserRouter>
      ) : (
        <Landing />
      )}
    </Suspense>
    </MotionRoot>
  </StrictMode>,
);
