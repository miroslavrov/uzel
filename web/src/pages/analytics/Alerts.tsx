import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Bell, BellOff, CheckCircle2, Clock, Coins, MoreHorizontal, Pencil, Plus, Send, ShieldAlert, Trash2, Wallet, Webhook, XCircle } from "lucide-react";
import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { Button, Confirm, CopyButton, Dialog, Empty, ErrorNote, Field, Input, Page, Pill, Spinner, Tabs } from "../../components/ui";
import { scopeLabel } from "../../lib/labels";
import { useSession } from "../../lib/session";
import { cn, fmtDateTime, num, rub } from "../../lib/utils";
import { analyticsApi, type AlertEvent, type AlertKind, type AlertRule, type AlertRuleInput } from "./api";
import { kindLabel, useFacets, useParam } from "./shared";
import { Hint, Menu, QueryBoundary, Select, Skeleton, Switch } from "./ui";

export function Alerts() {
  return (
    <QueryBoundary>
      <AlertsPage />
    </QueryBoundary>
  );
}

export const kindIcon: Record<AlertKind, typeof Bell> = { spend: Coins, budget: Wallet, error_rate: AlertTriangle, block_spike: ShieldAlert };
export const kindTone: Record<AlertKind, string> = { spend: "var(--external)", budget: "var(--waiting)", error_rate: "var(--block)", block_spike: "var(--mask)" };

const kindHint: Record<AlertKind, string> = {
  spend: "Расход за день или месяц превысил сумму",
  budget: "Любой бюджет израсходован на заданную долю",
  error_rate: "Модель отвечает сбоями чаще заданной доли",
  block_spike: "Блокировок за короткое время стало заметно больше обычного",
};

// ruleSummary — условие правила одной строкой.
export function ruleSummary(r: AlertRule) {
  switch (r.kind) {
    case "spend": {
      const who = r.scope === "global" || !r.scope ? "вся установка" : `${scopeLabel[r.scope as keyof typeof scopeLabel]?.toLowerCase() ?? r.scope} «${r.subject}»`;
      return `Расход за ${r.period === "day" ? "день" : "месяц"} выше ${rub(r.threshold)} · ${who}`;
    }
    case "budget":
      return `Бюджет израсходован на ${r.threshold}%`;
    case "error_rate":
      return `Сбоев ${r.model ? `модели ${r.model}` : "любой модели"} больше ${r.threshold}% за ${r.window_min} мин (от ${r.min_requests} запросов)`;
    case "block_spike":
      return `Не меньше ${r.threshold} блокировок за ${r.window_min} мин и вдвое больше обычного`;
  }
}

function AlertsPage() {
  const { can } = useSession();
  const write = can("alerts.write");
  const [tab, setTab] = useParam("tab", "rules");
  const [ruleFilter, setRuleFilter] = useParam("rule");
  const rules = useQuery({ queryKey: ["alert-rules"], queryFn: analyticsApi.rules });
  const [editing, setEditing] = useState<AlertRule | "new" | null>(null);
  const [removing, setRemoving] = useState<AlertRule | null>(null);
  const [secret, setSecret] = useState("");
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ predicate: (q) => String(q.queryKey[0]).startsWith("alert-") });

  const toggle = useMutation({ mutationFn: (r: AlertRule) => analyticsApi.updateRule(r.id, { enabled: !r.enabled }), onSuccess: refresh });
  const test = useMutation({
    mutationFn: (r: AlertRule) => analyticsApi.testRule(r.id),
    onSuccess: (res) => setNote(res.ok ? { ok: true, text: "Проверочное оповещение доставлено на веб-хук." } : { ok: false, text: `Веб-хук не принял оповещение: ${res.error}` }),
    onError: (e) => setNote({ ok: false, text: e instanceof Error ? e.message : String(e) }),
  });

  const list = rules.data?.rules ?? [];
  return (
    <Page
      title="Оповещения"
      description="Правила следят за расходами, бюджетами, сбоями моделей и всплесками блокировок. Срабатывания видны здесь и, если задан адрес, уходят на веб-хук с подписью."
      actions={
        write && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Правило
          </Button>
        )
      }
    >
      <div className="space-y-4">
        <Tabs
          value={tab}
          onChange={setTab}
          className="border-b border-border pb-2"
          items={[
            { value: "rules", label: `Правила${list.length ? ` · ${list.length}` : ""}` },
            { value: "history", label: "История срабатываний" },
          ]}
        />
        <ErrorNote>{rules.error instanceof Error ? rules.error.message : ""}</ErrorNote>
        {note && (
          <div role="status" className={cn("fade-in flex items-center gap-2 rounded-lg px-3 py-2 text-13", note.ok ? "bg-local/10 text-local" : "bg-block/10 text-block")}>
            {note.ok ? <CheckCircle2 className="size-4" /> : <XCircle className="size-4" />}
            <span className="min-w-0 flex-1">{note.text}</span>
            <button type="button" className="text-12 underline" onClick={() => setNote(null)}>
              Скрыть
            </button>
          </div>
        )}
        {tab === "rules" ? (
          rules.isLoading ? (
            <div className="space-y-2">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} className="h-[76px] rounded-xl" />
              ))}
            </div>
          ) : list.length === 0 ? (
            <div className="rounded-xl border border-border bg-card">
              <Empty icon={<Bell />} title="Правил пока нет" hint="Добавьте правило, чтобы узнавать о перерасходе, сбоях моделей и всплесках блокировок." action={write && <Button onClick={() => setEditing("new")}>Добавить правило</Button>} />
            </div>
          ) : (
            <div className="space-y-2">
              {list.map((r, i) => {
                const Icon = kindIcon[r.kind];
                return (
                  <div key={r.id} className={cn("chart-rise lift flex items-start gap-3 rounded-xl border border-border bg-card px-4 py-3", !r.enabled && "opacity-70")} style={{ "--i": i } as CSSProperties}>
                    <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg" style={{ background: `color-mix(in srgb, ${kindTone[r.kind]} 14%, transparent)`, color: kindTone[r.kind] }}>
                      <Icon className="size-4" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                        <span className="truncate text-14 font-medium">{r.name}</span>
                        {r.team && <Pill>{r.team}</Pill>}
                        {r.webhook_url && (
                          <Hint text={r.webhook_url}>
                            <span>
                              <Pill tone="blue">
                                <Webhook className="size-3" />
                                веб-хук
                              </Pill>
                            </span>
                          </Hint>
                        )}
                        {!r.enabled && <Pill>выключено</Pill>}
                      </div>
                      <div className="mt-0.5 text-13 text-muted-foreground">{ruleSummary(r)}</div>
                      <button
                        type="button"
                        onClick={() => {
                          setRuleFilter(r.id);
                          setTab("history");
                        }}
                        className="mt-1 inline-flex items-center gap-1 text-12 text-muted-foreground hover:text-foreground hover:underline"
                      >
                        <Clock className="size-3" />
                        {r.last_fired ? `Последнее срабатывание: ${fmtDateTime(r.last_fired)}` : "Ещё не срабатывало"}
                      </button>
                    </div>
                    {write && (
                      <div className="flex shrink-0 items-center gap-1">
                        <Switch checked={r.enabled} onChange={() => toggle.mutate(r)} label={r.enabled ? "Выключить правило" : "Включить правило"} />
                        <Menu
                          trigger={
                            <Button variant="ghost" size="icon" aria-label="Действия" className="text-muted-foreground">
                              <MoreHorizontal />
                            </Button>
                          }
                          items={[
                            { label: "Изменить", icon: <Pencil />, onSelect: () => setEditing(r) },
                            { label: "Проверить веб-хук", icon: <Send />, disabled: !r.webhook_url, onSelect: () => test.mutate(r) },
                            { label: "Удалить", icon: <Trash2 />, danger: true, onSelect: () => setRemoving(r) },
                          ]}
                        />
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )
        ) : (
          <History rules={list} rule={ruleFilter} onRule={setRuleFilter} />
        )}
      </div>

      <RuleDialog
        target={editing}
        webhooks={rules.data?.webhooks_enabled ?? false}
        onClose={() => setEditing(null)}
        onSaved={(s) => {
          setEditing(null);
          setSecret(s ?? "");
          refresh();
        }}
      />
      <Dialog open={!!secret} onOpenChange={(v) => !v && setSecret("")} title="Ключ подписи веб-хука" description="Показывается один раз. Получатель проверяет им подпись в заголовке X-Uzel-Signature.">
        <div className="space-y-3">
          <div className="flex items-center gap-2 rounded-lg bg-accent px-3 py-2">
            <code className="min-w-0 flex-1 break-all font-mono text-12">{secret}</code>
            <CopyButton text={secret} />
          </div>
          <p className="text-12 text-muted-foreground">Подпись: sha256=HMAC-SHA256(ключ, «время.тело»), время — из заголовка X-Uzel-Timestamp.</p>
          <div className="flex justify-end">
            <Button onClick={() => setSecret("")}>Готово</Button>
          </div>
        </div>
      </Dialog>
      <Confirm
        open={!!removing}
        onOpenChange={(v) => !v && setRemoving(null)}
        title="Удалить правило?"
        body={<>Правило «{removing?.name}» перестанет срабатывать. История его срабатываний останется.</>}
        confirm="Удалить"
        onConfirm={async () => {
          await analyticsApi.deleteRule(removing!.id);
          setRemoving(null);
          refresh();
        }}
      />
    </Page>
  );
}

const deliveryView: Record<AlertEvent["delivery"], { label: string; tone: "muted" | "green" | "orange" | "red"; icon: ReactNode }> = {
  none: { label: "только в панели", tone: "muted", icon: <Bell className="size-3" /> },
  pending: { label: "доставляется", tone: "orange", icon: <Clock className="size-3" /> },
  delivered: { label: "доставлено", tone: "green", icon: <CheckCircle2 className="size-3" /> },
  failed: { label: "не доставлено", tone: "red", icon: <XCircle className="size-3" /> },
};

function eventValue(e: AlertEvent) {
  if (e.kind === "spend") return `${rub(e.value)} из ${rub(e.threshold)}`;
  if (e.kind === "block_spike") return `${num(e.value)} при пороге ${num(e.threshold)}`;
  return `${String(Math.round(e.value * 10) / 10).replace(".", ",")}% при пороге ${e.threshold}%`;
}

export function EventRow({ e, index = 0, compact }: { e: AlertEvent; index?: number; compact?: boolean }) {
  const Icon = kindIcon[e.kind] ?? Bell;
  const d = deliveryView[e.delivery] ?? deliveryView.none;
  return (
    <div className={cn("chart-rise flex items-start gap-3", compact ? "py-2" : "px-4 py-3")} style={{ "--i": Math.min(index, 12) } as CSSProperties}>
      <span className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-lg" style={{ background: `color-mix(in srgb, ${kindTone[e.kind]} 14%, transparent)`, color: kindTone[e.kind] }}>
        <Icon className="size-3.5" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-baseline gap-x-2">
          <span className="min-w-0 truncate text-13 font-medium">{e.rule_name}</span>
          <span className="ml-auto shrink-0 text-12 tabular-nums text-muted-foreground">{fmtDateTime(e.fired_at)}</span>
        </div>
        <div className={cn("text-13 text-muted-foreground", compact && "line-clamp-2")}>{e.message}</div>
        {!compact && (
          <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
            <Pill>{eventValue(e)}</Pill>
            {e.team && <Pill>{e.team}</Pill>}
            <Hint text={e.delivery === "failed" || e.delivery === "pending" ? `Попыток: ${e.attempts}${e.last_error ? `. Последняя ошибка: ${e.last_error}` : ""}${e.next_attempt && e.delivery === "pending" ? `. Следующая: ${fmtDateTime(e.next_attempt)}` : ""}` : e.delivered_at ? `Принято ${fmtDateTime(e.delivered_at)}, попыток: ${e.attempts}` : "У правила не задан веб-хук"}>
              <span>
                <Pill tone={d.tone}>
                  {d.icon}
                  {d.label}
                </Pill>
              </span>
            </Hint>
          </div>
        )}
      </div>
    </div>
  );
}

function History({ rules, rule, onRule }: { rules: AlertRule[]; rule: string; onRule: (v: string) => void }) {
  const q = useInfiniteQuery({
    queryKey: ["alert-events", rule],
    queryFn: ({ pageParam }) => analyticsApi.events(pageParam, rule),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
  });
  const rows = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <div className="space-y-3">
      <Select label="Правило" all="Все правила" value={rule} onChange={onRule} options={rules.map((r) => ({ value: r.id, label: r.name }))} />
      <ErrorNote>{q.error instanceof Error ? q.error.message : ""}</ErrorNote>
      <div className="overflow-hidden rounded-xl border border-border bg-card">
        {q.isLoading ? (
          <Skeleton className="m-4 h-40" />
        ) : rows.length === 0 ? (
          <Empty icon={<BellOff />} title="Срабатываний нет" hint="Когда условие правила выполнится, запись появится здесь." />
        ) : (
          <div className="divide-y divide-border-soft">
            {rows.map((e, i) => (
              <EventRow key={e.id} e={e} index={i} />
            ))}
          </div>
        )}
      </div>
      {q.hasNextPage && (
        <div className="flex justify-center">
          <Button variant="outline" onClick={() => q.fetchNextPage()} disabled={q.isFetchingNextPage}>
            {q.isFetchingNextPage && <Spinner />}
            Показать ещё
          </Button>
        </div>
      )}
    </div>
  );
}

const blank: AlertRuleInput = { name: "", kind: "spend", enabled: true, team: "", scope: "global", subject: "", period: "day", model: "", threshold: 1000, window_min: 15, min_requests: 20, cooldown_min: 60, webhook_url: "" };

const thresholdLabel: Record<AlertKind, [string, string]> = {
  spend: ["Порог, ₽", "Срабатывает один раз за период, когда расход превысит сумму"],
  budget: ["Доля бюджета, %", "Проверяются все бюджеты из раздела «Бюджеты»"],
  error_rate: ["Доля сбоев, %", "Считаются ответы с кодом от 500"],
  block_spike: ["Блокировок за окно", "Дополнительно требуется вдвое превысить обычный уровень за прошлые сутки"],
};

function RuleDialog({ target, webhooks, onClose, onSaved }: { target: AlertRule | "new" | null; webhooks: boolean; onClose: () => void; onSaved: (secret?: string) => void }) {
  const [f, setF] = useState<AlertRuleInput>(blank);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const facets = useFacets();
  const { user } = useSession();
  const lead = user.role === "lead";
  useEffect(() => {
    if (!target) return;
    setError("");
    setF(target === "new" ? { ...blank, scope: lead ? "team" : "global", subject: lead ? (user.team ?? "") : "" } : { ...blank, ...target });
  }, [target, lead, user.team]);
  const set = (patch: AlertRuleInput) => setF((prev) => ({ ...prev, ...patch }));
  const kind = f.kind ?? "spend";
  const windowed = kind === "error_rate" || kind === "block_spike";
  const subjects = f.scope === "team" ? facets?.teams : f.scope === "project" ? facets?.projects : null;

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const body = { ...f, threshold: Number(f.threshold), window_min: Number(f.window_min), min_requests: Number(f.min_requests), cooldown_min: Number(f.cooldown_min) };
      const res = target === "new" ? await analyticsApi.createRule(body) : await analyticsApi.updateRule((target as AlertRule).id, body);
      onSaved(res.webhook_secret);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog wide open={!!target} onOpenChange={(v) => !v && onClose()} title={target === "new" ? "Новое правило" : "Правило оповещения"}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          {(Object.keys(kindLabel) as AlertKind[]).map((k) => {
            const Icon = kindIcon[k];
            return (
              <button key={k} type="button" disabled={target !== "new"} onClick={() => set({ kind: k, threshold: k === "spend" ? 1000 : k === "budget" ? 80 : k === "error_rate" ? 10 : 20 })} className={cn("flex items-start gap-2.5 rounded-lg border px-3 py-2 text-left transition-colors disabled:opacity-60", kind === k ? "border-brand bg-brand-tint" : "border-border enabled:hover:bg-accent")}>
                <Icon className="mt-0.5 size-4 shrink-0" style={{ color: kindTone[k] }} />
                <span>
                  <span className="block text-13 font-medium">{kindLabel[k]}</span>
                  <span className="block text-12 text-muted-foreground">{kindHint[k]}</span>
                </span>
              </button>
            );
          })}
        </div>
        <Field label="Название">
          <Input required maxLength={80} value={f.name ?? ""} onChange={(e) => set({ name: e.target.value })} placeholder="Например: расход команды платформы" />
        </Field>
        {kind === "spend" && (
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label="Чей расход">
              <Select label="Область" value={f.scope ?? "global"} onChange={(v) => set({ scope: v, subject: "" })} className="w-full" options={(lead ? ["team", "project", "key"] : ["global", "team", "project", "key", "owner"]).map((s) => ({ value: s, label: scopeLabel[s as keyof typeof scopeLabel] }))} />
            </Field>
            {f.scope !== "global" && (
              <Field label={scopeLabel[f.scope as keyof typeof scopeLabel] ?? "Значение"}>
                {f.scope === "key" ? (
                  <Select label="Ключ" value={f.subject ?? ""} onChange={(v) => set({ subject: v })} className="w-full" options={(facets?.keys ?? []).map((k) => ({ value: k.value, label: k.label || k.value }))} />
                ) : subjects?.length ? (
                  <Select label="Значение" value={f.subject ?? ""} onChange={(v) => set({ subject: v })} className="w-full" options={subjects.map((v) => ({ value: v, label: v }))} />
                ) : (
                  <Input value={f.subject ?? ""} onChange={(e) => set({ subject: e.target.value })} />
                )}
              </Field>
            )}
            <Field label="Период">
              <Select
                label="Период"
                value={f.period ?? "day"}
                onChange={(v) => set({ period: v as "day" | "month" })}
                className="w-full"
                options={[
                  { value: "day", label: "День" },
                  { value: "month", label: "Месяц" },
                ]}
              />
            </Field>
          </div>
        )}
        <div className="grid gap-3 sm:grid-cols-3">
          <Field label={thresholdLabel[kind][0]} hint={thresholdLabel[kind][1]}>
            <Input required inputMode="decimal" value={String(f.threshold ?? "")} onChange={(e) => set({ threshold: e.target.value.replace(",", ".") as unknown as number })} />
          </Field>
          {kind === "error_rate" && (
            <Field label="Модель" hint="Пусто — каждая модель отдельно">
              <Select label="Модель" all="Любая модель" value={f.model ?? ""} onChange={(v) => set({ model: v })} className="w-full" options={(facets?.models ?? []).map((v) => ({ value: v, label: v }))} />
            </Field>
          )}
          {windowed && (
            <Field label="Окно, мин">
              <Input inputMode="numeric" value={String(f.window_min ?? "")} onChange={(e) => set({ window_min: e.target.value as unknown as number })} />
            </Field>
          )}
          {kind === "error_rate" && (
            <Field label="Не меньше запросов" hint="Чтобы не срабатывать на единичных сбоях">
              <Input inputMode="numeric" value={String(f.min_requests ?? "")} onChange={(e) => set({ min_requests: e.target.value as unknown as number })} />
            </Field>
          )}
          {windowed && (
            <Field label="Пауза между срабатываниями, мин">
              <Input inputMode="numeric" value={String(f.cooldown_min ?? "")} onChange={(e) => set({ cooldown_min: e.target.value as unknown as number })} />
            </Field>
          )}
          {!lead && kind !== "spend" && (
            <Field label="Команда" hint="Пусто — вся установка">
              <Select label="Команда" all="Все команды" value={f.team ?? ""} onChange={(v) => set({ team: v })} className="w-full" options={(facets?.teams ?? []).map((v) => ({ value: v, label: v }))} />
            </Field>
          )}
        </div>
        <Field label="Веб-хук" hint={webhooks ? "Необязательно. Адрес должен входить в список разрешённых в настройках шлюза; запрос уходит через компонент исходящих соединений." : "Доставка на веб-хук выключена: в настройках шлюза не задан список разрешённых адресов. Оповещения видны в панели."}>
          <Input disabled={!webhooks} type="url" placeholder="http://hook:9000/hook" value={f.webhook_url ?? ""} onChange={(e) => set({ webhook_url: e.target.value })} className="font-mono text-12" />
        </Field>
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>
            Отмена
          </Button>
          <Button type="submit" busy={busy}>
            Сохранить
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
