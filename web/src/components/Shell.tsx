import { BarChart3, Bell, Boxes, LineChart, ChevronRight, FlaskConical, History, KeyRound, KeySquare, LogOut, Menu as MenuIcon, Moon, PanelLeftClose, PanelLeftOpen, ScrollText, Search, ShieldCheck, Sun, User as UserIcon, Users, Wallet } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, NavLink, useLocation, useNavigate } from "react-router-dom";
import { cn } from "../lib/utils";
import { api } from "../lib/api";
import type { Key, Permission, User } from "../lib/api";
import { roleLabel, useSession } from "../lib/session";
import { Button, CommandPalette, Dialog, DialogFooter, ErrorNote, Field, Kbd, Menu, PageTransition, PasswordInput, Sheet, Tooltip, motion, rules, toast, useHotkey, useZodForm, z, type CommandGroup } from "./kit";
import { NoticeBell } from "../pages/cabinet/Notices";
import { extendNav } from "../pages/cabinet/routes";

const nav = [
  { to: "/", label: "Обзор", icon: BarChart3, end: true },
  { to: "/analytics", label: "Аналитика", icon: LineChart, perm: "analytics.read" },
  { to: "/journal", label: "Журнал", icon: ScrollText },
  { to: "/alerts", label: "Оповещения", icon: Bell, perm: "alerts.read" },
  { to: "/keys", label: "Ключи", icon: KeyRound },
  { to: "/budgets", label: "Бюджеты", icon: Wallet },
  { to: "/policy", label: "Политика", icon: ShieldCheck },
  { to: "/models", label: "Модели", icon: Boxes },
  { to: "/users", label: "Пользователи", icon: Users, perm: "users.manage" },
  { to: "/audit", label: "Действия", icon: History, perm: "audit.read" },
  { to: "/playground", label: "Проверка запроса", icon: FlaskConical, perm: "check.run" },
] as { to: string; label: string; icon: typeof Users; end?: boolean; perm?: Permission }[];

// Группы бокового меню. Раздел, не названный ни в одной группе, попадает в последнюю:
// новый пункт достаточно дописать в nav.
const groups: { label: string; paths: string[] }[] = [
  { label: "Наблюдение", paths: ["/", "/analytics", "/journal", "/alerts"] },
  { label: "Доступ", paths: ["/keys", "/budgets", "/users"] },
  { label: "Защита данных", paths: ["/policy", "/playground", "/audit"] },
  { label: "Инфраструктура", paths: ["/models"] },
  { label: "Прочее", paths: [] },
];
// Разделы личного кабинета, заявок и защиты ответов.
extendNav(nav, groups);
const groupOf = (to: string) => groups.find((g) => g.paths.includes(to)) ?? groups[groups.length - 1];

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

function Sidebar({ collapsed, onNavigate, onCollapse }: { collapsed?: boolean; onNavigate?: () => void; onCollapse?: () => void }) {
  const { mode, can } = useSession();
  const items = nav.filter((n) => !n.perm || can(n.perm));
  return (
    <div className="flex h-full flex-col">
      <div className={cn("flex h-bar shrink-0 items-center gap-2", collapsed ? "justify-center" : "px-3.5")}>
        <Logo />
        {!collapsed && (
          <>
            <span className="text-14 font-semibold tracking-tight">Узел</span>
            <span className="ml-auto rounded-md bg-accent px-1.5 py-0.5 text-11 font-medium text-muted-foreground">{mode === "local_only" ? "только локальные" : "гибридный"}</span>
          </>
        )}
      </div>
      <nav className="flex-1 overflow-y-auto overflow-x-hidden p-2">
        {groups.map((g) => {
          const list = items.filter((n) => groupOf(n.to) === g);
          if (!list.length) return null;
          return (
            <div key={g.label} className="mb-3">
              {collapsed ? <div className="mx-2 mb-2 h-px bg-border first:hidden" /> : <div className="px-2.5 pb-1 pt-1.5 text-11 font-medium uppercase tracking-wider text-muted-foreground/80">{g.label}</div>}
              <div className="space-y-0.5">
                {list.map((n) => {
                  const link = (
                    <NavLink
                      key={n.to}
                      to={n.to}
                      end={n.end}
                      onClick={onNavigate}
                      aria-label={collapsed ? n.label : undefined}
                      className={({ isActive }) => cn("group relative flex h-8 items-center gap-2.5 rounded-lg text-13 transition-colors touch:h-10 touch:text-14", collapsed ? "justify-center" : "px-2.5", isActive ? "font-medium text-foreground" : "text-muted-foreground hover:text-foreground")}
                    >
                      {({ isActive }) => (
                        <>
                          {isActive ? <motion.span layoutId={collapsed === undefined ? "nav-active-m" : "nav-active"} className="absolute inset-0 rounded-lg bg-accent" transition={{ type: "spring", stiffness: 500, damping: 40 }} /> : <span className="absolute inset-0 rounded-lg bg-accent opacity-0 transition-opacity group-hover:opacity-60" />}
                          <n.icon className={cn("relative size-4 shrink-0", isActive && "text-brand")} />
                          {!collapsed && <span className="relative truncate">{n.label}</span>}
                        </>
                      )}
                    </NavLink>
                  );
                  return collapsed ? (
                    <Tooltip key={n.to} content={n.label} side="right">
                      {link}
                    </Tooltip>
                  ) : (
                    link
                  );
                })}
              </div>
            </div>
          );
        })}
      </nav>
      {onCollapse && (
        <div className="border-t border-border p-2">
          <Tooltip content={collapsed ? "Развернуть меню" : "Свернуть меню"} side="right">
            <Button variant="ghost" aria-label={collapsed ? "Развернуть меню" : "Свернуть меню"} className={cn("w-full text-muted-foreground hover:text-foreground", collapsed ? "px-0" : "justify-start px-2.5")} onClick={onCollapse}>
              {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
              {!collapsed && "Свернуть"}
            </Button>
          </Tooltip>
        </div>
      )}
    </div>
  );
}

export function Shell({ onLogout, children }: { onLogout: () => void; children: ReactNode }) {
  const { user, can } = useSession();
  const [drawer, setDrawer] = useState(false);
  const [password, setPassword] = useState(false);
  const [palette, setPalette] = useState(false);
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("uzel-sidebar") === "collapsed");
  const theme = useTheme();
  const location = useLocation();
  const navigate = useNavigate();
  const current = nav.find((n) => (n.end ? location.pathname === n.to : location.pathname.startsWith(n.to)));

  useHotkey("k", () => setPalette((v) => !v));
  const toggleCollapsed = () => {
    localStorage.setItem("uzel-sidebar", collapsed ? "open" : "collapsed");
    setCollapsed(!collapsed);
  };

  // Ключи и пользователи для поиска загружаются при открытии палитры.
  const [found, setFound] = useState<{ keys: Key[]; users: User[] } | null>(null);
  const canUsers = can("users.manage");
  useEffect(() => {
    if (!palette) return;
    let alive = true;
    Promise.all([api.keys().catch(() => []), canUsers ? api.users().catch(() => []) : Promise.resolve([])]).then(([keys, users]) => alive && setFound({ keys, users }));
    return () => {
      alive = false;
    };
  }, [palette, canUsers]);

  const commands = useMemo<CommandGroup[]>(
    () => [
      {
        heading: "Разделы",
        items: nav.filter((n) => !n.perm || can(n.perm)).map((n) => ({ id: "nav:" + n.to, label: n.label, hint: groupOf(n.to).label, icon: <n.icon />, onSelect: () => navigate(n.to) })),
      },
      {
        heading: "Ключи",
        items: (found?.keys ?? []).map((k) => ({
          id: "key:" + k.id,
          label: k.name,
          hint: k.revoked_at ? "отозван" : [k.owner, k.team].filter(Boolean).join(" · ") || k.prefix + "…",
          icon: <KeyRound />,
          keywords: [k.owner, k.team, k.project, k.prefix].filter(Boolean),
          onSelect: () => navigate("/keys?q=" + encodeURIComponent(k.name)),
        })),
      },
      {
        heading: "Пользователи",
        items: (found?.users ?? []).map((u) => ({ id: "user:" + u.id, label: u.name || u.login, hint: `${u.login} · ${roleLabel[u.role].toLowerCase()}`, icon: <UserIcon />, keywords: [u.login, u.team].filter(Boolean), onSelect: () => navigate("/users?q=" + encodeURIComponent(u.login)) })),
      },
      {
        heading: "Действия",
        items: [
          { id: "act:theme", label: theme.dark ? "Включить светлую тему" : "Включить тёмную тему", icon: theme.dark ? <Sun /> : <Moon />, keywords: ["тема", "оформление"], onSelect: theme.toggle },
          { id: "act:password", label: "Сменить пароль", icon: <KeySquare />, onSelect: () => setPassword(true) },
          { id: "act:logout", label: "Выйти из панели", icon: <LogOut />, keywords: ["выход"], onSelect: onLogout },
        ],
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [found, theme.dark, user.role],
  );

  const display = user.name || user.login;
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);

  return (
    <div className="flex h-full">
      <motion.aside initial={false} animate={{ width: collapsed ? 56 : 240 }} transition={{ duration: 0.22, ease: [0.23, 1, 0.32, 1] }} className="hidden shrink-0 overflow-hidden border-r border-border bg-sidebar md:block">
        <div className="h-full" style={{ width: collapsed ? 56 : 240 }}>
          <Sidebar collapsed={collapsed} onCollapse={toggleCollapsed} />
        </div>
      </motion.aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-bar shrink-0 items-center gap-2 border-b border-border bg-background/80 px-2 backdrop-blur md:px-4">
          <Button variant="ghost" size="icon" aria-label="Меню" className="md:hidden" onClick={() => setDrawer(true)}>
            <MenuIcon className="!size-4" />
          </Button>
          <nav aria-label="Хлебные крошки" className="flex min-w-0 items-center gap-1.5 text-13">
            <Link to="/" className="hidden rounded text-muted-foreground hover:text-foreground sm:inline">
              Узел
            </Link>
            {current && (
              <>
                <ChevronRight className="hidden size-3.5 shrink-0 text-muted-foreground/60 sm:block" />
                <span className="hidden whitespace-nowrap text-muted-foreground lg:inline">{groupOf(current.to).label}</span>
                <ChevronRight className="hidden size-3.5 shrink-0 text-muted-foreground/60 lg:block" />
              </>
            )}
            <span aria-current="page" className="truncate font-medium text-foreground max-md:text-14">
              {current?.label ?? "Узел"}
            </span>
          </nav>
          <div className="ml-auto flex items-center gap-1">
            <button
              type="button"
              onClick={() => setPalette(true)}
              className="hidden h-8 w-56 items-center gap-2 rounded-lg border border-border bg-card px-2.5 text-13 text-muted-foreground shadow-l1 transition-colors hover:bg-accent sm:flex lg:w-64"
            >
              <Search className="size-3.5" />
              <span className="flex-1 text-left">Поиск и команды</span>
              <Kbd>{mac ? "⌘" : "Ctrl"}</Kbd>
              <Kbd>K</Kbd>
            </button>
            <Button variant="ghost" size="icon" aria-label="Поиск и команды" className="text-muted-foreground sm:hidden" onClick={() => setPalette(true)}>
              <Search />
            </Button>
            <NoticeBell />
            <Tooltip content={theme.dark ? "Светлая тема" : "Тёмная тема"} side="bottom">
              <Button variant="ghost" size="icon" aria-label={theme.dark ? "Светлая тема" : "Тёмная тема"} className="text-muted-foreground hover:text-foreground" onClick={theme.toggle}>
                <motion.span key={String(theme.dark)} initial={{ rotate: -60, opacity: 0 }} animate={{ rotate: 0, opacity: 1 }} transition={{ duration: 0.25 }} className="flex">
                  {theme.dark ? <Sun /> : <Moon />}
                </motion.span>
              </Button>
            </Tooltip>
            <Menu
              className="min-w-[220px]"
              trigger={
                <button type="button" aria-label="Меню пользователя" className="ml-1 flex items-center gap-2 rounded-full p-0.5 outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring md:rounded-lg md:pr-2">
                  <span className="flex size-7 items-center justify-center rounded-full bg-brand text-11 font-semibold uppercase text-white touch:size-8">{display.slice(0, 2)}</span>
                  <span className="hidden max-w-[140px] truncate text-13 md:inline">{display}</span>
                </button>
              }
              items={[
                {
                  heading: (
                    <span className="block">
                      <span className="block truncate text-13 font-medium text-foreground">{display}</span>
                      <span className="block truncate">
                        {user.login} · {roleLabel[user.role].toLowerCase()}
                        {user.team && ` · ${user.team}`}
                      </span>
                    </span>
                  ),
                },
                { separator: true },
                { label: "Сменить пароль", icon: <KeySquare />, onSelect: () => setPassword(true) },
                { label: theme.dark ? "Светлая тема" : "Тёмная тема", icon: theme.dark ? <Sun /> : <Moon />, onSelect: theme.toggle },
                { separator: true },
                { label: "Выйти", icon: <LogOut />, onSelect: onLogout },
              ]}
            />
          </div>
        </header>
        <main className="min-h-0 flex-1 overflow-y-auto">
          <PageTransition id={location.pathname}>{children}</PageTransition>
        </main>
      </div>
      <Sheet open={drawer} onOpenChange={setDrawer} side="left" bare title="Разделы" description="Переход между разделами панели" className="w-[280px] max-w-[85vw] bg-sidebar">
        <Sidebar onNavigate={() => setDrawer(false)} />
      </Sheet>
      <CommandPalette open={palette} onOpenChange={setPalette} groups={commands} loading={palette && !found} placeholder="Раздел, ключ, пользователь или действие…" />
      <Dialog open={password} onOpenChange={setPassword} title="Смена пароля" description="После смены пароля остальные ваши сеансы закроются.">
        <PasswordForm onDone={() => setPassword(false)} />
      </Dialog>
    </div>
  );
}

const passwordSchema = z
  .object({
    current: z.string().min(1, "Введите текущий пароль"),
    next: rules.password,
    repeat: z.string(),
  })
  .refine((v) => v.next === v.repeat, { path: ["repeat"], message: "Пароли не совпадают" })
  .refine((v) => v.next !== v.current || v.next.length < 10, { path: ["next"], message: "Новый пароль совпадает с текущим" });

function PasswordForm({ onDone }: { onDone: () => void }) {
  const form = useZodForm(passwordSchema, { current: "", next: "", repeat: "" });
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;
  const submit = form.handleSubmit(async (v) => {
    setError("");
    try {
      await api.changePassword(v.current, v.next);
      toast.success("Пароль изменён");
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  });
  return (
    <form onSubmit={submit} noValidate className="space-y-4">
      <Field label="Текущий пароль" error={errors.current?.message}>
        <PasswordInput autoFocus autoComplete="current-password" invalid={!!errors.current} {...form.register("current")} />
      </Field>
      <Field label="Новый пароль" hint="Не короче 10 знаков." error={errors.next?.message}>
        <PasswordInput autoComplete="new-password" invalid={!!errors.next} {...form.register("next")} />
      </Field>
      <Field label="Новый пароль ещё раз" error={errors.repeat?.message}>
        <PasswordInput autoComplete="new-password" invalid={!!errors.repeat} {...form.register("repeat")} />
      </Field>
      <ErrorNote>{error}</ErrorNote>
      <DialogFooter>
        <Button variant="outline" onClick={onDone}>
          Отмена
        </Button>
        <Button type="submit" busy={isSubmitting}>
          Сменить пароль
        </Button>
      </DialogFooter>
    </form>
  );
}
