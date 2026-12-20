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

export type Role = "admin" | "security" | "lead" | "viewer" | "developer";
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
  | "alerts.write"
  | "cabinet.use"
  | "claims.decide"
  | "staff.invite";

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

// ---- Личный кабинет, заявки, уведомления, кэш и проверка ответов ----

// CodedError — отказ шлюза с кодом причины: по нему панель решает, что показать.
export class CodedError extends ApiError {
  constructor(
    status: number,
    message: string,
    public code: string,
  ) {
    super(status, message);
  }
}

// signIn — вход с кодом второго фактора. Без кода шлюз отвечает totp_required.
export async function signIn(login: string, password: string, code: string): Promise<Session> {
  const resp = await raw("POST", "/auth/login", { login, password, code });
  if (!resp.ok) {
    const data = await resp.json().catch(() => null);
    throw new CodedError(resp.status, data?.error?.message ?? `Ошибка ${resp.status}`, data?.error?.code ?? "");
  }
  return openSession(resp);
}

export interface Profile {
  must_change: boolean;
  totp_enabled: boolean;
  models: string[] | null;
  max_rpm: number;
  max_keys: number;
  password_at?: string;
}
export interface ProfileView {
  user: User;
  profile: Profile;
  backup_codes_left: number;
  totp_required: boolean;
  password_rules: string[];
}
export interface LoginSession {
  id: string;
  agent: string;
  ip: string;
  started_at: string;
  seen_at: string;
  expires_at: string;
  current: boolean;
}
export interface Notice {
  id: string;
  time: string;
  kind: "claim" | "key" | "budget" | "block" | string;
  title: string;
  body: string;
  link?: string;
  read_at?: string;
}
export interface OwnBudget {
  id: string;
  scope: Scope;
  subject: string;
  period: "day" | "month";
  limit: number;
  spent: number;
  left: number;
  percent: number;
  title: string;
}
export interface Warning {
  level: "info" | "warn" | "danger";
  text: string;
  link?: string;
}
export interface Summary {
  days: number;
  stats: Stats;
  budgets: OwnBudget[];
  warnings: Warning[];
  keys_active: number;
  keys_total: number;
  claims_pending: number;
  limits: { models: string[] | null; max_rpm: number; max_keys: number };
}
export interface OwnModel {
  id: string;
  zone: "local" | "external";
  price_in: number;
  price_out: number;
  allowed: boolean;
}
export type ClaimKind = "key" | "model" | "rpm" | "budget";
export type ClaimStatus = "pending" | "approved" | "rejected" | "cancelled" | "expired";
export interface ClaimParams {
  name?: string;
  models?: string[];
  days?: number;
  model?: string;
  rpm?: number;
  limit?: number;
}
export interface Claim {
  id: string;
  user_id: string;
  login: string;
  team: string;
  kind: ClaimKind;
  params: ClaimParams;
  reason: string;
  status: ClaimStatus;
  created_at: string;
  expires_at: string;
  decided_by?: string;
  decided_at?: string;
  comment?: string;
  result?: string;
}
export interface ClaimStep {
  id: string;
  time: string;
  actor: string;
  action: "created" | "approved" | "rejected" | "cancelled" | "expired" | "applied" | "failed";
  comment?: string;
}
export interface Staff extends User {
  models: string[];
  max_rpm: number;
  max_keys: number;
  keys: number;
  totp_enabled: boolean;
  status: "invited" | "active" | "disabled";
}
export interface StaffLimits {
  models: string[];
  max_rpm: number;
  max_keys: number;
}
export interface InviteLink {
  invite_token: string;
  invite_expires_at: string;
}
export type ReplyAction = "pass" | "redact" | "cut";
export type InjectAction = "mark" | "local" | "block";
export interface Protection {
  cache: { enabled: boolean; ttl_seconds: number; models: string[]; keys: string[]; shared: boolean };
  reply: { enabled: boolean; secret: ReplyAction; personal: ReplyAction };
  injection: { enabled: boolean; action: InjectAction };
  auth: { totp_roles: Role[] };
}
export interface CacheDay {
  day: string;
  model: string;
  hits: number;
  misses: number;
  saved: number;
}
export interface ProtectionView {
  protection: Protection;
  version: number;
  broken: boolean;
  cache_available: boolean;
  cache_stats: CacheDay[];
  injection_rules: { name: string; title: string }[];
}

export const cabinet = {
  profile: () => call<ProfileView>("GET", "/cabinet/profile"),
  sessions: () => call<{ sessions: LoginSession[] }>("GET", "/cabinet/sessions").then((r) => r.sessions),
  endSession: (id: string) => call<void>("DELETE", `/cabinet/sessions/${id}`),
  totpSetup: () => call<{ secret: string; uri: string; qr: string }>("POST", "/cabinet/totp/setup", {}),
  totpEnable: (code: string) => call<{ backup_codes: string[] }>("POST", "/cabinet/totp/enable", { code }),
  totpDisable: (password: string, code: string) => call<void>("POST", "/cabinet/totp/disable", { password, code }),
  totpBackup: (password: string, code: string) => call<{ backup_codes: string[] }>("POST", "/cabinet/totp/backup", { password, code }),

  notices: (before?: string, limit = 30) => call<{ notices: Notice[]; unread: number }>("GET", `/notices?limit=${limit}${before ? `&before=${encodeURIComponent(before)}` : ""}`),
  readNotices: (ids: string[] | "all") => call<{ unread: number }>("POST", "/notices/read", ids === "all" ? { all: true } : { ids }),

  summary: (days: number) => call<Summary>("GET", `/cabinet/summary?days=${days}`),
  models: () => call<{ models: OwnModel[]; max_rpm: number; max_keys: number }>("GET", "/cabinet/models"),
  keys: () => call<{ keys: Key[] }>("GET", "/cabinet/keys").then((r) => r.keys),
  issueKey: (k: { name: string; models: string[]; rpm: number; days: number }) => call<{ key: Key; secret: string }>("POST", "/cabinet/keys", k),
  reissueKey: (id: string) => call<{ key: Key; secret: string }>("POST", `/cabinet/keys/${id}/reissue`, {}),
  revokeKey: (id: string) => call<void>("DELETE", `/cabinet/keys/${id}`),
  requests: (f: { decision?: string; key?: string; before?: string; limit?: number }) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v) q.set(k, String(v));
    return call<{ requests: RequestLog[] }>("GET", `/cabinet/requests?${q}`).then((r) => r.requests);
  },

  myClaims: () => call<{ claims: Claim[] }>("GET", "/claims/mine").then((r) => r.claims),
  createClaim: (kind: ClaimKind, params: ClaimParams, reason: string) => call<{ claim: Claim }>("POST", "/claims", { kind, params, reason }),
  cancelClaim: (id: string) => call<{ claim: Claim }>("POST", `/claims/${id}/cancel`, {}),
  claim: (id: string) => call<{ claim: Claim; steps: ClaimStep[] }>("GET", `/claims/${id}`),
  claims: (status?: string) => call<{ claims: Claim[] }>("GET", `/claims${status ? `?status=${status}` : ""}`).then((r) => r.claims),
  decideClaim: (id: string, approve: boolean, comment: string) => call<{ claim: Claim }>("POST", `/claims/${id}/decide`, { approve, comment }),

  staff: () => call<{ staff: Staff[]; teams: string[] }>("GET", "/staff"),
  invite: (s: { login: string; name: string; team: string } & StaffLimits) => call<{ user: Staff } & InviteLink>("POST", "/staff", s),
  updateStaff: (id: string, s: Partial<{ name: string; disabled: boolean; reset_totp: boolean } & StaffLimits>) => call<{ user: Staff }>("PATCH", `/staff/${id}`, s),
  reinvite: (id: string) => call<InviteLink>("POST", `/staff/${id}/invite`, {}),

  protection: () => call<ProtectionView>("GET", "/protection"),
  saveProtection: (version: number, protection: Protection) => call<ProtectionView>("PUT", "/protection", { version, protection }),

  // Приглашение открывается без входа в панель.
  inviteCheck: async (token: string) => {
    const resp = await raw("POST", "/auth/invite/check", { token });
    const data = await resp.json().catch(() => null);
    if (!resp.ok) throw new ApiError(resp.status, data?.error?.message ?? `Ошибка ${resp.status}`);
    return data as { login: string; name: string; team: string; expires_at: string; password_rules: string[] };
  },
  inviteAccept: async (token: string, password: string) => {
    const resp = await raw("POST", "/auth/invite/accept", { token, password });
    if (!resp.ok) {
      const data = await resp.json().catch(() => null);
      throw new ApiError(resp.status, data?.error?.message ?? `Ошибка ${resp.status}`);
    }
  },
};

// watchNotices держит соединение SSE с шлюзом и сообщает число непрочитанных
// уведомлений. EventSource не умеет передавать токен в заголовке, поэтому
// поток читается через fetch. Возвращает функцию остановки.
export function watchNotices(onUnread: (n: number) => void): () => void {
  const stop = new AbortController();
  (async () => {
    let delay = 1000;
    while (!stop.signal.aborted) {
      try {
        let resp = await fetch("/admin/api/notices/stream", { headers: { Authorization: "Bearer " + access }, signal: stop.signal });
        if (resp.status === 401 && (await auth.refresh())) {
          resp = await fetch("/admin/api/notices/stream", { headers: { Authorization: "Bearer " + access }, signal: stop.signal });
        }
        if (resp.status === 401) return;
        if (resp.ok && resp.body) {
          delay = 1000;
          const reader = resp.body.getReader();
          const text = new TextDecoder();
          let buf = "";
          for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            buf += text.decode(value, { stream: true });
            let end: number;
            while ((end = buf.indexOf("\n\n")) >= 0) {
              const event = buf.slice(0, end);
              buf = buf.slice(end + 2);
              const data = event.split("\n").find((l) => l.startsWith("data: "));
              if (data) {
                try {
                  onUnread(JSON.parse(data.slice(6)).unread);
                } catch {
                  // строка потока не разобрана: ждём следующую
                }
              }
            }
          }
        }
      } catch {
        // соединение оборвалось: переподключаемся
      }
      if (stop.signal.aborted) return;
      await new Promise((r) => setTimeout(r, delay));
      delay = Math.min(delay * 2, 30000);
    }
  })();
  return () => stop.abort();
}
