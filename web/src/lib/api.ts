export type Decision = "external" | "mask" | "local" | "block";
export type DataClass = "secret" | "personal" | "internal" | "document";

export interface Key {
  id: string;
  name: string;
  owner: string;
  team: string;
  project: string;
  rpm: number;
  prefix: string;
  models: string[];
  created_at: string;
  expires_at?: string;
  revoked_at?: string;
}

export interface Finding {
  class: DataClass;
  rule: string;
  start: number;
  end: number;
  decoded?: boolean;
  message: number;
}

export interface RequestLog {
  id: string;
  time: string;
  key_id: string;
  key_name: string;
  owner: string;
  team: string;
  project: string;
  api: string;
  model_requested: string;
  model_used: string;
  zone: string;
  decision: Decision | "";
  reason: string;
  findings: Finding[] | null;
  policy_version: number;
  status: number;
  error?: string;
  tokens_in: number;
  tokens_out: number;
  cost: number;
  duration_ms: number;
  stream: boolean;
  fallback: boolean;
}

export interface Dictionary {
  domains: string[] | null;
  repos: string[] | null;
  subnets: string[] | null;
  codenames: string[] | null;
  regexes: string[] | null;
}

export interface Policy {
  version: number;
  actions: Record<DataClass, Decision>;
  on_error: "local" | "block";
  local_model: string;
  dictionary: Dictionary;
}

export interface PolicyVersion {
  policy: Policy;
  created_at: string;
  author: string;
}

export interface Model {
  id: string;
  zone: "local" | "external";
  base_url: string;
  upstream_model: string;
  price_in: number;
  price_out: number;
  fallback?: string[];
  disabled?: boolean;
}

export interface Provider {
  id: string;
  name: string;
  zone: "local" | "external";
  base_url: string;
  api_key_env: string;
  disabled: boolean;
  // panel — ключ введён в панели, env — взят из переменной окружения шлюза,
  // env_missing — переменная указана, но пуста, none — ключа нет.
  key: "panel" | "env" | "env_missing" | "none";
  // Только в запросе: новый ключ и признак удаления сохранённого.
  api_key?: string;
  clear_key?: boolean;
}
export interface CatalogModel {
  id: string;
  provider: string;
  upstream_model?: string;
  price_in: number;
  price_out: number;
  fallback?: string[];
  disabled?: boolean;
}
export interface Catalog {
  version: number;
  providers: Provider[];
  models: CatalogModel[];
  mode: string;
  secrets: boolean;
  egress: boolean;
}
export interface Resilience {
  retries: number;
  backoff_ms: number;
  breaker_failures: number;
  breaker_open_s: number;
  connect_timeout_ms: number;
  header_timeout_s: number;
  stream_idle_s: number;
}
export interface ProviderCheck {
  ok: boolean;
  status?: number;
  latency_ms?: number;
  error?: string;
  note?: string;
}

export interface Totals {
  requests: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
}
export interface Group extends Totals {
  name: string;
}
export interface Day extends Totals {
  date: string;
  external: number;
  mask: number;
  local: number;
  block: number;
}
export interface Stats {
  total: Totals;
  decisions: Partial<Record<Decision, number>>;
  classes: Partial<Record<DataClass, number>>;
  days: Day[];
  models: Group[];
  keys: Group[];
  owners: Group[];
  teams: Group[];
  projects: Group[];
}

export type Scope = "global" | "key" | "owner" | "team" | "project";
export interface Budget {
  id: string;
  scope: Scope;
  subject: string;
  period: "day" | "month";
  limit: number;
  spent: number;
  created_at: string;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

export type Role = "admin" | "security" | "lead" | "viewer";
export type Permission =
  | "check.run"
  | "overview.read"
  | "journal.read"
  | "keys.read"
  | "keys.issue"
  | "keys.revoke"
  | "budgets.read"
  | "budgets.write"
  | "policy.read"
  | "policy.write"
  | "models.read"
  | "models.write"
  | "users.manage"
  | "audit.read"
  | "analytics.read"
  | "alerts.read"
  | "alerts.write";

export interface User {
  id: string;
  login: string;
  name: string;
  role: Role;
  team: string;
  disabled: boolean;
  created_at: string;
  self?: boolean;
}
export interface Session {
  user: User;
  permissions: Permission[];
  mode: string;
}
export interface AdminEvent {
  id: string;
  time: string;
  actor: string;
  action: string;
  target: string;
  status: number;
}

// Токен доступа живёт только в памяти страницы. Токен обновления лежит в
// cookie, недоступной сценариям; по нему страница получает новый токен доступа.
let access = "";
let onUnauthorized: () => void = () => {};
let onForbidden: () => void = () => {};
let refreshing: Promise<Session | null> | null = null;

async function raw(method: string, path: string, body?: unknown) {
  try {
    return await fetch("/admin/api" + path, {
      method,
      credentials: "same-origin",
      headers: {
        ...(access ? { Authorization: "Bearer " + access } : {}),
        ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, "Шлюз недоступен. Проверьте соединение.");
  }
}

async function openSession(resp: Response): Promise<Session> {
  const data = await resp.json().catch(() => null);
  if (!resp.ok) throw new ApiError(resp.status, data?.error?.message ?? `Ошибка ${resp.status}`);
  access = data.access_token;
  return { user: data.user, permissions: data.permissions ?? [], mode: data.mode };
}

export const auth = {
  login: async (login: string, password: string) => openSession(await raw("POST", "/auth/login", { login, password })),
  // refresh возвращает сеанс или null, если войти нужно заново. Одновременные
  // вызовы делят один запрос: токен обновления одноразовый.
  refresh: () => {
    refreshing ??= (async () => {
      try {
        for (let attempt = 0; ; attempt++) {
          const resp = await raw("POST", "/auth/refresh");
          if (resp.ok) return await openSession(resp);
          // Другая вкладка могла обновить токен на мгновение раньше — cookie уже новая.
          if (resp.status !== 401 || attempt > 0) return null;
          await new Promise((r) => setTimeout(r, 300));
        }
      } catch {
        return null;
      } finally {
        refreshing = null;
      }
    })();
    return refreshing;
  },
  logout: async () => {
    await raw("POST", "/auth/logout").catch(() => {});
    access = "";
  },
  onUnauthorized: (fn: () => void) => {
    onUnauthorized = fn;
  },
  // Отказ по правам означает, что роль изменили во время сеанса.
  onForbidden: (fn: () => void) => {
    onForbidden = fn;
  },
  me: async (): Promise<Session | null> => {
    const resp = await raw("GET", "/me");
    if (!resp.ok) return null;
    const data = await resp.json();
    return { user: data.user, permissions: data.permissions ?? [], mode: data.mode };
  },
};

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let resp = await raw(method, path, body);
  if (resp.status === 401 && (await auth.refresh())) resp = await raw(method, path, body);
  if (resp.status === 204) return undefined as T;
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    if (resp.status === 401) {
      access = "";
      onUnauthorized();
    }
    if (resp.status === 403) onForbidden();
    throw new ApiError(resp.status, data?.error?.message ?? `Ошибка ${resp.status}`);
  }
  return data as T;
}

// Ответ проверки текста: что шлюз сделал бы с таким запросом. Границы — в единицах строки JavaScript.
export interface CheckFinding {
  class: DataClass;
  rule: string;
  start: number;
  end: number;
  decoded?: boolean;
  outside?: boolean;
}
export interface CheckResult {
  decision: Decision;
  policy_decision: Decision;
  reason: string;
  findings: CheckFinding[];
  policy_version: number;
  masked?: string;
  note?: string;
  local_model?: string;
}

export const api = {
  check: (text: string) => call<CheckResult>("POST", "/check", { text }),
  changePassword: (current: string, next: string) => call<void>("PUT", "/me/password", { current, new: next }),
  users: () => call<{ users: User[] }>("GET", "/users").then((r) => r.users),
  createUser: (u: { login: string; name: string; role: string; team: string; password: string }) => call<{ user: User }>("POST", "/users", u),
  updateUser: (
    id: string,
    u: Partial<{
      name: string;
      role: string;
      team: string;
      disabled: boolean;
      password: string;
    }>,
  ) => call<{ user: User }>("PATCH", `/users/${id}`, u),
  deleteUser: (id: string) => call<void>("DELETE", `/users/${id}`),
  events: () => call<{ events: AdminEvent[] }>("GET", "/events").then((r) => r.events),
  stats: (days: number) => call<Stats>("GET", `/stats?days=${days}`),
  keys: () => call<{ keys: Key[] }>("GET", "/keys").then((r) => r.keys),
  createKey: (k: { name: string; owner: string; team: string; project: string; rpm: number; models: string[]; expires_at?: string }) => call<{ key: Key; secret: string }>("POST", "/keys", k),
  revokeKey: (id: string) => call<void>("DELETE", `/keys/${id}`),
  requests: (f: { decision?: string; key_id?: string; before?: string; limit?: number }) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v) q.set(k, String(v));
    return call<{ requests: RequestLog[] }>("GET", `/requests?${q}`).then((r) => r.requests);
  },
  policy: () => call<Policy>("GET", "/policy"),
  savePolicy: (p: Omit<Policy, "version">) => call<Policy>("PUT", "/policy", p),
  policyHistory: () => call<{ versions: PolicyVersion[] }>("GET", "/policy/history").then((r) => r.versions),
  models: () =>
    call<{
      models: Model[];
      mode: string;
      detector: boolean;
      egress: boolean;
      states?: Record<string, "closed" | "open" | "half_open">;
    }>("GET", "/models"),
  catalog: () => call<Catalog>("GET", "/catalog"),
  saveCatalog: (c: Pick<Catalog, "version" | "providers" | "models">) => call<Catalog>("PUT", "/catalog", c),
  checkProvider: (id: string) => call<ProviderCheck>("POST", `/providers/${encodeURIComponent(id)}/check`),
  resilience: () => call<{ version: number; settings: Resilience }>("GET", "/resilience"),
  saveResilience: (version: number, settings: Resilience) => call<{ version: number; settings: Resilience }>("PUT", "/resilience", { version, settings }),
  budgets: () => call<{ budgets: Budget[] }>("GET", "/budgets").then((r) => r.budgets),
  createBudget: (b: { scope: Scope; subject: string; period: string; limit: number }) => call<Budget>("POST", "/budgets", b),
  deleteBudget: (id: string) => call<void>("DELETE", `/budgets/${id}`),
};

// Для разделов аналитики, журнала и оповещений (pages/analytics/api.ts).
export const apiCall = call;
// apiDownload получает файл выгрузки тем же способом, что и остальные запросы: с токеном доступа.
export async function apiDownload(path: string) {
  let resp = await raw("GET", path);
  if (resp.status === 401 && (await auth.refresh())) resp = await raw("GET", path);
  if (!resp.ok) throw new ApiError(resp.status, `Ошибка ${resp.status}`);
  return resp;
}
