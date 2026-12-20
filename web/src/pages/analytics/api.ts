import { apiCall, apiDownload, type DataClass, type Decision, type RequestLog } from "../../lib/api";

// Показатели группы запросов. Совпадают с analytics.Metrics на стороне шлюза.
export interface Metrics {
  requests: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
  errors: number;
  rejected: number;
  error_rate: number;
  external: number;
  masked: number;
  local: number;
  blocked: number;
  masked_share: number;
  blocked_share: number;
  fallbacks: number;
  breaker_open: number;
  p50: number;
  p95: number;
  p99: number;
  avg: number;
  streams: number;
  ttfb_p50: number;
  ttfb_p95: number;
  ttfb_avg: number;
  overhead_p50: number;
  overhead_p95: number;
  overhead_avg: number;
  with_findings: number;
  findings: Record<DataClass, number>;
}

export type MetricKey = Exclude<keyof Metrics, "findings">;

export interface GroupRow extends Metrics {
  key: string;
  label?: string;
}
export interface Point extends Metrics {
  t: string;
  group: string;
}
export interface Series {
  step: Step | "";
  group: string;
  from: string;
  to: string;
  source: "rollup" | "journal";
  buckets: string[];
  total: Metrics;
  groups: GroupRow[];
  points: Point[];
  previous?: Series;
}

export type Step = "hour" | "day" | "week";
export type GroupBy = "team" | "project" | "key" | "model" | "provider" | "decision" | "zone" | `tag:${string}`;

// Отбор запросов: общий для журнала, сеансов и агрегатов.
export interface Filter {
  from?: string;
  to?: string;
  team?: string;
  project?: string;
  key_id?: string;
  model?: string;
  provider?: string;
  zone?: string;
  decision?: string;
  class?: string;
  status?: string;
  // Метки вида «ключ=значение»; запрос должен нести все перечисленные.
  tag?: string | string[];
  q?: string;
  session?: string;
}

export const filterKeys = ["from", "to", "team", "project", "key_id", "model", "provider", "zone", "decision", "class", "status", "tag", "q", "session"] as const;

export interface SeriesQuery extends Filter {
  step?: Step;
  group?: GroupBy;
  top?: number;
  order?: "requests" | "cost" | "tokens" | "errors" | "blocked";
  compare?: boolean;
}

export function query(params: object) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === "" || v === false) continue;
    if (Array.isArray(v)) v.forEach((x) => q.append(k, String(x)));
    else q.set(k, v === true ? "1" : String(v));
  }
  return q.toString();
}

export interface JournalItem extends RequestLog {
  session?: string;
  tags?: Record<string, string>;
  provider?: string;
  ttfb_ms?: number;
  upstream_ms?: number;
  breaker_open?: boolean;
}
export interface Page<T> {
  items: T[];
  next_cursor: string;
}

export interface AgentSession {
  id: string;
  started: string;
  last: string;
  steps: number;
  errors: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
  duration_ms: number;
  key_name: string;
  team: string;
  project: string;
  models: string[];
  decision: Decision | "";
}
export interface SessionStep extends JournalItem {
  gap_ms: number;
}
export interface SessionDetail {
  id: string;
  started: string;
  ended: string;
  wall_ms: number;
  truncated: boolean;
  total: Metrics;
  steps: SessionStep[];
}

export interface Facets {
  teams: string[] | null;
  projects: string[] | null;
  keys: { value: string; label: string }[] | null;
  models: string[] | null;
  providers: string[] | null;
  tag_keys: string[] | null;
}

export type AlertKind = "spend" | "budget" | "error_rate" | "block_spike";
export interface AlertRule {
  id: string;
  name: string;
  kind: AlertKind;
  enabled: boolean;
  team: string;
  scope?: string;
  subject?: string;
  period?: "day" | "month";
  model?: string;
  threshold: number;
  window_min?: number;
  min_requests?: number;
  cooldown_min?: number;
  webhook_url?: string;
  has_secret?: boolean;
  last_fired?: string;
  created_at: string;
  created_by: string;
}
export type AlertRuleInput = Partial<Omit<AlertRule, "id" | "created_at" | "created_by" | "has_secret" | "last_fired">>;
export interface AlertEvent {
  id: string;
  rule_id: string;
  rule_name: string;
  kind: AlertKind;
  team: string;
  fired_at: string;
  subject: string;
  value: number;
  threshold: number;
  message: string;
  delivery: "none" | "pending" | "delivered" | "failed";
  attempts: number;
  next_attempt?: string;
  last_error?: string;
  delivered_at?: string;
}

async function download(path: string, fallbackName: string) {
  const resp = await apiDownload(path);
  const name = /filename="([^"]+)"/.exec(resp.headers.get("Content-Disposition") ?? "")?.[1] ?? fallbackName;
  const url = URL.createObjectURL(await resp.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export const analyticsApi = {
  series: (q: SeriesQuery) => apiCall<Series>("GET", `/analytics/series?${query(q)}`),
  seriesCSV: (q: SeriesQuery) => download(`/analytics/series.csv?${query(q)}`, "uzel-analytics.csv"),
  facets: () => apiCall<Facets>("GET", "/analytics/facets"),
  journal: (f: Filter, cursor: string, limit = 100) => apiCall<Page<JournalItem>>("GET", `/journal?${query({ ...f, cursor, limit })}`),
  journalCSV: (f: Filter) => download(`/journal.csv?${query(f)}`, "uzel-journal.csv"),
  sessions: (f: Filter, cursor: string) => apiCall<Page<AgentSession>>("GET", `/sessions?${query({ ...f, cursor, limit: 40 })}`),
  session: (id: string) => apiCall<SessionDetail>("GET", `/sessions/${id.split("/").map(encodeURIComponent).join("/")}`),
  rules: () => apiCall<{ rules: AlertRule[]; webhooks_enabled: boolean }>("GET", "/alerts/rules"),
  createRule: (r: AlertRuleInput) => apiCall<{ rule: AlertRule; webhook_secret?: string }>("POST", "/alerts/rules", r),
  updateRule: (id: string, r: AlertRuleInput) => apiCall<{ rule: AlertRule; webhook_secret?: string }>("PATCH", `/alerts/rules/${id}`, r),
  deleteRule: (id: string) => apiCall<void>("DELETE", `/alerts/rules/${id}`),
  testRule: (id: string) => apiCall<{ ok: boolean; error?: string }>("POST", `/alerts/rules/${id}/test`),
  events: (cursor: string, ruleId = "", limit = 50) => apiCall<Page<AlertEvent>>("GET", `/alerts/events?${query({ cursor, rule_id: ruleId, limit })}`),
};
