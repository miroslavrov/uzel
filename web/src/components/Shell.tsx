import * as RD from "@radix-ui/react-dialog";
import { BarChart3, Boxes, KeyRound, LogOut, Menu, Moon, ScrollText, ShieldCheck, Sun, Wallet } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { NavLink, useLocation } from "react-router-dom";
import { cn } from "../lib/utils";
import { Button } from "./ui";

const nav = [
  { to: "/", label: "Обзор", icon: BarChart3, end: true },
  { to: "/journal", label: "Журнал", icon: ScrollText },
  { to: "/keys", label: "Ключи", icon: KeyRound },
  { to: "/budgets", label: "Бюджеты", icon: Wallet },
  { to: "/policy", label: "Политика", icon: ShieldCheck },
  { to: "/models", label: "Модели", icon: Boxes },
];

export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={cn("size-6", className)} aria-hidden>
      <rect width="32" height="32" rx="8" fill="var(--brand)" />
      <g fill="none" stroke="#fff" strokeWidth="2.4" strokeLinecap="round">
        <path d="M8 11h5l6 10h5" />
        <path d="M8 21h5l1.6-2.7M17.4 13.7 19 11h5" />
      </g>
      <circle cx="16" cy="16" r="2.6" fill="#fff" />
    </svg>
  );
}

function useTheme() {
  const [dark, setDark] = useState(() => document.documentElement.classList.contains("dark"));
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
  }, [dark]);
  return {
    dark,
    toggle: () => {
      localStorage.setItem("uzel-theme", dark ? "light" : "dark");
      setDark(!dark);
    },
  };
}

function Sidebar({ mode, theme, onLogout, onNavigate }: { mode: string; theme: ReturnType<typeof useTheme>; onLogout: () => void; onNavigate?: () => void }) {
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-bar shrink-0 items-center gap-2 px-3">
        <Logo />
        <span className="text-14 font-semibold tracking-tight">Узел</span>
        <span className="ml-auto rounded-md bg-accent px-1.5 py-0.5 text-11 font-medium text-muted-foreground">{mode === "local_only" ? "только локальные" : "гибридный"}</span>
      </div>
      <nav className="flex-1 space-y-0.5 overflow-y-auto p-2">
        {nav.map((n) => (
          <NavLink
            key={n.to}
            to={n.to}
            end={n.end}
            onClick={onNavigate}
            className={({ isActive }) =>
              cn("flex h-8 items-center gap-2.5 rounded-lg px-2.5 text-13 touch:h-10 touch:text-14", isActive ? "bg-accent font-medium text-foreground" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground")
            }
          >
            <n.icon className="size-4 shrink-0" />
            {n.label}
          </NavLink>
        ))}
      </nav>
      <div className="flex items-center gap-1 border-t border-border p-2">
        <Button variant="ghost" className="flex-1 justify-start px-2.5 text-muted-foreground hover:text-foreground" onClick={onLogout}>
          <LogOut /> Выйти
        </Button>
        <Button variant="ghost" size="icon" aria-label={theme.dark ? "Светлая тема" : "Тёмная тема"} className="text-muted-foreground hover:text-foreground" onClick={theme.toggle}>
          {theme.dark ? <Sun /> : <Moon />}
        </Button>
      </div>
    </div>
  );
}

export function Shell({ mode, onLogout, children }: { mode: string; onLogout: () => void; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  // Тема одна на обе копии бокового меню: постоянную и выдвижную.
  const theme = useTheme();
  const location = useLocation();
  const current = nav.find((n) => (n.end ? location.pathname === n.to : location.pathname.startsWith(n.to)));

  return (
    <div className="flex h-full">
      <aside className="hidden w-[232px] shrink-0 border-r border-border bg-sidebar md:block">
        <Sidebar mode={mode} theme={theme} onLogout={onLogout} />
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-bar shrink-0 items-center gap-2 border-b border-border px-2 md:hidden">
          <RD.Root open={open} onOpenChange={setOpen}>
            <RD.Trigger asChild>
              <Button variant="ghost" size="icon" aria-label="Меню">
                <Menu className="!size-4" />
              </Button>
            </RD.Trigger>
            <RD.Portal>
              <RD.Overlay className="fade-in fixed inset-0 z-40 bg-black/40" />
              <RD.Content className="drawer-in fixed inset-y-0 left-0 z-50 w-[280px] max-w-[85vw] border-r border-border bg-sidebar outline-none">
                <RD.Title className="sr-only">Разделы</RD.Title>
                <RD.Description className="sr-only">Переход между разделами панели</RD.Description>
                <Sidebar mode={mode} theme={theme} onLogout={onLogout} onNavigate={() => setOpen(false)} />
              </RD.Content>
            </RD.Portal>
          </RD.Root>
          <Logo className="size-5" />
          <span className="truncate text-14 font-medium">{current?.label ?? "Узел"}</span>
        </header>
        <main key={location.pathname} className="rise min-h-0 flex-1 overflow-y-auto">
          {children}
        </main>
      </div>
    </div>
  );
}
