import { ArrowRight, RefreshCw, ScrollText } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Button, Card, Dialog, EmptyState as Empty, ErrorNote, Page, Pill, Spinner } from "../../components/kit";
import { DecisionPill } from "../../components/ui";
import { cabinet, type Finding, type RequestLog } from "../../lib/api";
import { classLabel, decisionLabel, decisions, errorLabel, reasonLabel, ruleLabel } from "../../lib/labels";
import { useData } from "../../lib/useData";
import { cn, duration, fmtDateTime, num, rub } from "../../lib/utils";
import "./cabinet.css";
import { Select, useInfinite } from "./ui";

const PAGE = 40;
const cols = "grid-cols-[150px_120px_minmax(0,1fr)_minmax(0,1.4fr)_90px_90px]";

const injectionNames: Record<string, string> = {
  ignore_previous: "требование забыть прежние инструкции",
  role_override: "подмена роли модели",
  system_tag: "поддельная служебная разметка",
  exfiltrate: "указание передать секреты",
  reveal_prompt: "указание раскрыть системную подсказку",
  hide_from_user: "указание скрыть действия от пользователя",
};

// Название правила: находки в ответе модели и в результатах инструментов
// приходят с приставкой.
export function findingRule(f: Finding) {
  if (f.rule.startsWith("reply:")) return ruleLabel(f.rule.slice(6));
  if (f.rule.startsWith("injection.")) return injectionNames[f.rule.slice(10)] ?? f.rule;
  return ruleLabel(f.rule);
}
export function findingPlace(f: Finding) {
  if (f.rule.startsWith("reply:")) return "ответ модели";
  if (f.rule.startsWith("injection.")) return `результат инструмента, сообщение ${f.message + 1}`;
  return f.message >= 0 ? `сообщение ${f.message + 1}` : f.message === -1 ? "системная подсказка" : f.message === -2 ? "описания инструментов" : "текст запроса";
}
// Причина решения: части от проверки ответа и защиты от внедрения приходят словами.
export const why = (reason: string) =>
  reason
    .split("; ")
    .map((p) => (/[а-яё]/i.test(p) ? p[0].toUpperCase() + p.slice(1) : reasonLabel(p)))
    .join("; ");

export function CabinetRequests() {
  const [params, setParams] = useSearchParams();
  const decision = params.get("decision") ?? "";
  const key = params.get("key") ?? "";
  const set = (name: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(name, value);
    else next.delete(name);
    setParams(next, { replace: true });
  };
  const keys = useData(cabinet.keys, []);
  const list = useInfinite<RequestLog>(
    (before) => cabinet.requests({ decision, key, before, limit: PAGE }),
    (r) => r.time,
    PAGE,
    [decision, key],
  );
  const [selected, setSelected] = useState<RequestLog | null>(null);

  return (
    <Page
      wide
      title="Мои запросы"
      description="Запросы по вашим ключам: куда шлюз направил запрос и почему. Текст запросов и ответов шлюз не хранит — в журнале только решение, модель, объём и место срабатывания правил."
      actions={
        <Button variant="outline" size="icon" aria-label="Обновить" onClick={list.reload}>
          <RefreshCw className={cn(list.state === "loading" && "animate-spin")} />
        </Button>
      }
    >
      <div className="space-y-3">
        <div className="grid grid-cols-2 gap-2 sm:flex">
          <Select label="Решение" className="sm:w-52" value={decision || "all"} onChange={(v) => set("decision", v === "all" ? "" : v)} options={[{ value: "all", label: "Все решения" }, ...decisions.map((d) => ({ value: d as string, label: decisionLabel[d] }))]} />
          <Select label="Ключ" className="sm:w-60" value={key || "all"} onChange={(v) => set("key", v === "all" ? "" : v)} options={[{ value: "all", label: "Все ключи" }, ...(keys.data ?? []).map((k) => ({ value: k.id, label: k.name }))]} />
        </div>
        <ErrorNote>{list.error}</ErrorNote>
        <Card className="overflow-hidden">
          {list.items.length === 0 && list.state === "loading" ? (
            <Skeleton />
          ) : list.items.length === 0 ? (
            !list.error && <Empty icon={<ScrollText />} title="Запросов нет" hint={decision || key ? "Под выбранные условия ничего не подходит." : "Список заполнится, когда по вашим ключам пойдут запросы."} />
          ) : (
            <div className="divide-y divide-border">
              <div className={cn("hidden gap-4 px-4 py-2 text-12 text-muted-foreground lg:grid", cols)}>
                <span>Время</span>
                <span>Решение</span>
                <span>Ключ</span>
                <span>Модель</span>
                <span className="text-right">Токены</span>
                <span className="text-right">Стоимость</span>
              </div>
              {list.items.map((r) => (
                <button key={r.id} type="button" onClick={() => setSelected(r)} className="block w-full px-4 py-2.5 text-left transition-colors hover:bg-accent/50 focus-visible:bg-accent/50 focus-visible:outline-none">
                  <div className={cn("hidden items-center gap-4 text-13 lg:grid", cols)}>
                    <span className="tabular-nums text-muted-foreground">{fmtDateTime(r.time)}</span>
                    <span className="flex items-center gap-1">
                      <DecisionPill decision={r.decision} />
                      {r.status >= 400 && <Pill tone="orange">{r.status}</Pill>}
                      {r.reason.includes("ответ из кэша") && <Pill tone="green">Из кэша</Pill>}
                    </span>
                    <span className="truncate">{r.key_name}</span>
                    <ModelPath r={r} />
                    <span className="text-right tabular-nums">{num(r.tokens_in + r.tokens_out)}</span>
                    <span className="text-right tabular-nums">{rub(r.cost)}</span>
                  </div>
                  <div className="space-y-1 lg:hidden">
                    <div className="flex items-center gap-2">
                      <DecisionPill decision={r.decision} />
                      {r.status >= 400 && <Pill tone="orange">{r.status}</Pill>}
                      {r.reason.includes("ответ из кэша") && <Pill tone="green">Из кэша</Pill>}
                      <span className="ml-auto text-12 tabular-nums text-muted-foreground">{fmtDateTime(r.time)}</span>
                    </div>
                    <div className="flex items-center gap-2 text-13">
                      <span className="min-w-0 flex-1 truncate font-medium">{r.key_name}</span>
                      <span className="tabular-nums text-muted-foreground">{rub(r.cost)}</span>
                    </div>
                    <div className="text-12 text-muted-foreground">
                      <ModelPath r={r} />
                    </div>
                  </div>
                </button>
              ))}
            </div>
          )}
        </Card>
        {/* Метка конца списка: когда она появляется в окне, подгружается следующая порция. */}
        <div ref={list.sentinel} className="flex h-10 items-center justify-center text-12 text-muted-foreground">
          {list.items.length > 0 && (list.state === "loading" ? <Spinner /> : list.state === "end" ? `Показаны все записи: ${num(list.items.length)}` : null)}
        </div>
      </div>
      <Details row={selected} onClose={() => setSelected(null)} />
    </Page>
  );
}

function Skeleton() {
  return (
    <div className="divide-y divide-border">
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="flex items-center gap-4 px-4 py-3">
          <span className="h-3 w-24 animate-pulse rounded bg-accent" />
          <span className="h-5 w-20 animate-pulse rounded-md bg-accent" />
          <span className="h-3 flex-1 animate-pulse rounded bg-accent" />
          <span className="hidden h-3 w-16 animate-pulse rounded bg-accent sm:block" />
        </div>
      ))}
    </div>
  );
}

function ModelPath({ r }: { r: RequestLog }) {
  const rerouted = r.model_used && r.model_used !== r.model_requested;
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className={cn("truncate", rerouted && "text-muted-foreground line-through decoration-muted-foreground/50")}>{r.model_requested || "—"}</span>
      {rerouted && (
        <>
          <ArrowRight className="size-3 shrink-0 text-muted-foreground" />
          <span className="truncate">{r.model_used}</span>
        </>
      )}
    </span>
  );
}

function Details({ row, onClose }: { row: RequestLog | null; onClose: () => void }) {
  // Последняя открытая запись остаётся на экране, пока окно закрывается.
  const [last, setLast] = useState(row);
  useEffect(() => {
    if (row) setLast(row);
  }, [row]);
  const r = row ?? last;
  return (
    <Dialog open={!!row} onOpenChange={(v) => !v && onClose()} title="Запрос" description={r ? fmtDateTime(r.time) : undefined} wide>
      {r && (
        <div className="space-y-5">
          <div className="flex flex-wrap items-center gap-2">
            <DecisionPill decision={r.decision} />
            <Pill tone={r.status >= 400 ? "orange" : "muted"}>Ответ {r.status}</Pill>
            {r.fallback && <Pill tone="orange">Резервная модель</Pill>}
            {r.stream && <Pill>Поток</Pill>}
            <Pill>{r.api === "anthropic" ? "API Anthropic" : "API OpenAI"}</Pill>
            <Pill>Политика v{r.policy_version}</Pill>
          </div>
          <dl className="grid grid-cols-1 gap-x-6 gap-y-3 text-13 sm:grid-cols-2">
            <Item label="Причина решения" value={why(r.reason)} />
            {r.error && <Item label="Отказ" value={errorLabel(r.error)} />}
            <Item label="Ключ" value={r.key_name} />
            <Item label="Запрошенная модель" value={r.model_requested || "—"} />
            <Item label="Ответила модель" value={r.model_used ? `${r.model_used} (${r.zone === "local" ? "локальная" : "внешняя"})` : "—"} />
            <Item label="Токены" value={`${num(r.tokens_in)} на входе, ${num(r.tokens_out)} на выходе`} />
            <Item label="Стоимость и время" value={`${rub(r.cost)} · ${duration(r.duration_ms)}`} />
          </dl>
          <div>
            <div className="mb-2 text-13 font-medium">Срабатывания</div>
            {r.findings?.length ? (
              <div className="divide-y divide-border rounded-lg border border-border">
                {r.findings.map((f, i) => (
                  <div key={i} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-13">
                    <span className="font-medium">{findingRule(f)}</span>
                    <span className="text-muted-foreground">{(f.class as string) === "injection" ? "Внедрение инструкций" : (classLabel[f.class] ?? f.class)}</span>
                    {f.decoded && <Pill tone="purple">в закодированном виде</Pill>}
                    <span className="ml-auto text-12 tabular-nums text-muted-foreground">
                      {findingPlace(f)}
                      {f.rule !== "detector" && `, символы ${f.start}–${f.end}`}
                    </span>
                  </div>
                ))}
              </div>
            ) : (
              <p className="text-13 text-muted-foreground">Проверка ничего не нашла.</p>
            )}
            <p className="mt-2 text-12 text-muted-foreground">Журнал хранит только место срабатывания. Сами найденные значения и текст запроса не сохраняются.</p>
          </div>
          <div className="font-mono text-11 text-muted-foreground">{r.id}</div>
        </div>
      )}
    </Dialog>
  );
}

function Item({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-12 text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 break-words">{value}</dd>
    </div>
  );
}
