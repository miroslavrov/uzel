import { ArrowRight, RefreshCw, ScrollText } from "lucide-react";
import { useEffect, useState } from "react";
import { Button, Card, DecisionPill, Dialog, Empty, ErrorNote, Loading, Page, Pill, Select } from "../components/ui";
import { api, type RequestLog } from "../lib/api";
import { classLabel, decisionLabel, decisions, errorLabel, reasonLabel, ruleLabel } from "../lib/labels";
import { useData } from "../lib/useData";
import { cn, duration, fmtDateTime, num, rub } from "../lib/utils";

const PAGE = 50;

export function Journal() {
  const [decision, setDecision] = useState("");
  const [keyId, setKeyId] = useState("");
  const [rows, setRows] = useState<RequestLog[]>([]);
  const [more, setMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [selected, setSelected] = useState<RequestLog | null>(null);
  const keys = useData(api.keys, []);
  const first = useData(() => api.requests({ decision, key_id: keyId, limit: PAGE }), [decision, keyId]);

  useEffect(() => {
    if (first.data) {
      setRows(first.data);
      setMore(first.data.length === PAGE);
    }
  }, [first.data]);

  const loadMore = async () => {
    setLoadingMore(true);
    try {
      const next = await api.requests({ decision, key_id: keyId, limit: PAGE, before: rows[rows.length - 1].time });
      setRows([...rows, ...next]);
      setMore(next.length === PAGE);
    } finally {
      setLoadingMore(false);
    }
  };

  return (
    <Page
      wide
      title="Журнал"
      description="Каждый запрос: кто отправил, какое решение принял шлюз и почему. Текст запросов и ответов в журнал не попадает."
      actions={
        <Button variant="outline" size="icon" aria-label="Обновить" onClick={first.reload}>
          <RefreshCw className={cn(first.loading && "animate-spin")} />
        </Button>
      }
    >
      <div className="space-y-3">
        <div className="grid grid-cols-2 gap-2 sm:flex">
          <Select aria-label="Решение" value={decision} onChange={(e) => setDecision(e.target.value)} className="sm:w-48">
            <option value="">Все решения</option>
            {decisions.map((d) => (
              <option key={d} value={d}>
                {decisionLabel[d]}
              </option>
            ))}
          </Select>
          <Select aria-label="Ключ" value={keyId} onChange={(e) => setKeyId(e.target.value)} className="sm:w-56">
            <option value="">Все ключи</option>
            {keys.data?.map((k) => (
              <option key={k.id} value={k.id}>
                {k.name}
              </option>
            ))}
          </Select>
        </div>
        <ErrorNote>{first.error}</ErrorNote>
        <Card className="overflow-hidden">
          {!first.data ? (
            !first.error && <Loading />
          ) : rows.length === 0 ? (
            <Empty icon={<ScrollText />} title="Записей нет" hint={decision || keyId ? "Под выбранные условия ничего не подходит." : "Журнал заполнится, когда через шлюз пойдут запросы."} />
          ) : (
            <div className="divide-y divide-border">
              <div className="hidden grid-cols-[150px_110px_minmax(0,1.2fr)_minmax(0,1.4fr)_90px_90px] gap-4 px-4 py-2 text-12 text-muted-foreground lg:grid">
                <span>Время</span>
                <span>Решение</span>
                <span>Ключ</span>
                <span>Модель</span>
                <span className="text-right">Токены</span>
                <span className="text-right">Стоимость</span>
              </div>
              {rows.map((r) => (
                <button key={r.id} type="button" onClick={() => setSelected(r)} className="block w-full px-4 py-2.5 text-left hover:bg-accent/50 focus-visible:bg-accent/50 focus-visible:outline-none">
                  <div className="hidden grid-cols-[150px_110px_minmax(0,1.2fr)_minmax(0,1.4fr)_90px_90px] items-center gap-4 text-13 lg:grid">
                    <span className="tabular-nums text-muted-foreground">{fmtDateTime(r.time)}</span>
                    <span>
                      <DecisionPill decision={r.decision} />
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
        {more && (
          <div className="flex justify-center">
            <Button variant="outline" busy={loadingMore} onClick={loadMore}>
              Показать ещё
            </Button>
          </div>
        )}
      </div>
      <Details row={selected} onClose={() => setSelected(null)} />
    </Page>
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
            <Item label="Причина решения" value={reasonLabel(r.reason)} />
            {r.error && <Item label="Отказ" value={errorLabel(r.error)} />}
            <Item label="Ключ" value={r.key_name} />
            <Item label="Владелец" value={[r.owner, r.team, r.project].filter(Boolean).join(" · ") || "—"} />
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
                    <span className="font-medium">{ruleLabel(f.rule)}</span>
                    <span className="text-muted-foreground">{classLabel[f.class] ?? f.class}</span>
                    {f.decoded && <Pill tone="purple">в закодированном виде</Pill>}
                    <span className="ml-auto text-12 tabular-nums text-muted-foreground">
                      {f.message >= 0 ? `сообщение ${f.message + 1}` : f.message === -1 ? "системная подсказка" : f.message === -2 ? "описания инструментов" : "текст запроса"}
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
