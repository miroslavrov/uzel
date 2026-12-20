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

const TOKEN_KEY = "uzel-admin-token";
let onUnauthorized: () => void = () => {};

export const auth = {
  get: () => sessionStorage.getItem(TOKEN_KEY) ?? "",
  set: (t: string) => sessionStorage.setItem(TOKEN_KEY, t),
  clear: () => sessionStorage.removeItem(TOKEN_KEY),
  onUnauthorized: (fn: () => void) => {
    onUnauthorized = fn;
  },
};

async function call<T>(method: string, path: string, body?: unknown, token = auth.get()): Promise<T> {
  let resp: Response;
  try {
    resp = await fetch("/admin/api" + path, {
      method,
      headers: { Authorization: "Bearer " + token, ...(body !== undefined ? { "Content-Type": "application/json" } : {}) },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, "Шлюз недоступен. Проверьте соединение.");
  }
  if (resp.status === 204) return undefined as T;
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    if (resp.status === 401 && token === auth.get() && token) onUnauthorized();
    throw new ApiError(resp.status, data?.error?.message ?? `Ошибка ${resp.status}`);
  }
  return data as T;
}

export const api = {
  me: (token: string) => call<{ role: string; mode: string }>("GET", "/me", undefined, token),
  stats: (days: number) => call<Stats>("GET", `/stats?days=${days}`),
  keys: () => call<{ keys: Key[] }>("GET", "/keys").then((r) => r.keys),
  createKey: (k: { name: string; owner: string; team: string; project: string; rpm: number; models: string[]; expires_at?: string }) =>
    call<{ key: Key; secret: string }>("POST", "/keys", k),
  revokeKey: (id: string) => call<void>("DELETE", `/keys/${id}`),
  requests: (f: { decision?: string; key_id?: string; before?: string; limit?: number }) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v) q.set(k, String(v));
    return call<{ requests: RequestLog[] }>("GET", `/requests?${q}`).then((r) => r.requests);
  },
  policy: () => call<Policy>("GET", "/policy"),
  savePolicy: (p: Omit<Policy, "version">) => call<Policy>("PUT", "/policy", p),
  policyHistory: () => call<{ versions: PolicyVersion[] }>("GET", "/policy/history").then((r) => r.versions),
  models: () => call<{ models: Model[]; mode: string; detector: boolean; egress: boolean; states?: Record<string, "closed" | "open" | "half_open"> }>("GET", "/models"),
  budgets: () => call<{ budgets: Budget[] }>("GET", "/budgets").then((r) => r.budgets),
  createBudget: (b: { scope: Scope; subject: string; period: string; limit: number }) => call<Budget>("POST", "/budgets", b),
  deleteBudget: (id: string) => call<void>("DELETE", `/budgets/${id}`),
};
