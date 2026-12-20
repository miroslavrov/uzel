import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowRight, Download, GitBranch, ListFilter, RefreshCw, ScrollText, Search, Tag, Workflow, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router-dom";
import { decisionColor, fmt } from "../components/charts/theme";
import { Button, CopyButton, EmptyState, ErrorNote, Input, Page, Pill, Popover, Segmented, Sheet, Spinner, Tooltip } from "../components/kit";
import { DecisionPill } from "../components/ui";
import { classes, classLabel, decisionLabel, decisions, errorLabel, reasonLabel, ruleLabel } from "../lib/labels";
import { useSession } from "../lib/session";
import { cn, duration, fmtDateTime, num, plural, rub } from "../lib/utils";
import { analyticsApi, type AgentSession, type Filter, type JournalItem, type SessionStep } from "./analytics/api";
import { range, usePeriod } from "./analytics/period";
import { useFacets } from "./analytics/shared";
import { Chip, FilterSelect, PeriodPicker, QueryBoundary, Skel } from "./analytics/ui";

export function Journal() {
  return (
    <QueryBoundary>
      <JournalPage />
    </QueryBoundary>
  );
}

// Поля отбора, которые хранятся в адресной строке помимо периода.
const fields = ["team", "project", "key_id", "model", "provider", "zone", "decision", "class", "status", "q", "session"] as const;
type Field = (typeof fields)[number];

const statusOptions = [
  { value: "ok", label: "Успешные" },
  { value: "error", label: "Все отказы и сбои" },
  { value: "4xx", label: "Отказы клиенту (4xx)" },
  { value: "5xx", label: "Сбои (5xx)" },
];
const zoneOptions = [
  { value: "local", label: "Локальная зона", dot: "var(--local)" },
  { value: "external", label: "Внешняя зона", dot: "var(--external)" },
];

function useFilters() {
  const [params, setParams] = useSearchParams();
  const values = useMemo(() => {
    const v = {} as Record<Field, string>;
    for (const f of fields) v[f] = params.get(f) ?? "";
    return v;
  }, [params]);
  const tags = useMemo(() => params.getAll("tag"), [params]);
  const update = (fn: (p: URLSearchParams) => void) =>
    setParams(
      (prev) => {
        const p = new URLSearchParams(prev);
        fn(p);
        return p;
      },
      { replace: true },
    );
  return {
    values,
    tags,
    view: params.get("view") === "sessions" ? ("sessions" as const) : ("requests" as const),
    set: (name: Field | "view", value: string) => update((p) => (value ? p.set(name, value) : p.delete(name))),
    addTag: (tag: string) => update((p) => !p.getAll("tag").includes(tag) && p.append("tag", tag)),
    removeTag: (tag: string) =>
      update((p) => {
        const rest = p.getAll("tag").filter((t) => t !== tag);
        p.delete("tag");
        rest.forEach((t) => p.append("tag", t));
      }),
    reset: () =>
      update((p) => {
        fields.forEach((f) => p.delete(f));
        p.delete("tag");
      }),
  };
}

function JournalPage() {
  const { period, setPeriod } = usePeriod("30d");
  const f = useFilters();
  const facets = useFacets();
  const { user } = useSession();
  const qc = useQueryClient();
  const [selected, setSelected] = useState<JournalItem | null>(null);
  const [session, setSession] = useState("");
  const [showFilters, setShowFilters] = useState(false);

  const filter: Filter = useMemo(() => ({ ...range(period), ...f.values, tag: f.tags }), [period, f.values, f.tags]);
  const active = fields.filter((k) => f.values[k]).length + f.tags.length;
  const keyName = (id: string) => facets?.keys?.find((k) => k.value === id)?.label || id;
  const opts = (list?: string[] | null) => (list ?? []).map((v) => ({ value: v, label: v }));

  const chipText: Record<Field, (v: string) => string> = {
    team: (v) => `Команда: ${v}`,
    project: (v) => `Проект: ${v}`,
    key_id: (v) => `Ключ: ${keyName(v)}`,
    model: (v) => `Модель: ${v}`,
    provider: (v) => `Поставщик: ${v}`,
    zone: (v) => (v === "local" ? "Локальная зона" : "Внешняя зона"),
    decision: (v) => decisionLabel[v as keyof typeof decisionLabel] ?? v,
    class: (v) => `Находки: ${classLabel[v as keyof typeof classLabel] ?? v}`,
    status: (v) => statusOptions.find((o) => o.value === v)?.label ?? v,
    q: (v) => `Идентификатор: ${v}`,
    session: (v) => `Сеанс: ${v}`,
  };

  return (
    <Page
      wide
      title="Журнал"
      description="Каждый запрос: кто отправил, какое решение принял шлюз и почему. Текст запросов и ответов в журнал не попадает."
      actions={
        <>
          <PeriodPicker period={period} onChange={setPeriod} />
          <Tooltip content="Выгрузить отобранные записи в CSV">
            <Button variant="outline" size="icon" aria-label="Выгрузить в CSV" onClick={() => analyticsApi.journalCSV(filter)}>
              <Download />
            </Button>
          </Tooltip>
          <Button variant="outline" size="icon" aria-label="Обновить" onClick={() => qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === "journal" || q.queryKey[0] === "sessions" })}>
            <RefreshCw />
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            label="Вид"
            value={f.view}
            onChange={(v) => f.set("view", v === "sessions" ? v : "")}
            items={[
              { value: "requests", label: "Запросы" },
              { value: "sessions", label: "Сеансы" },
            ]}
          />
          <SearchBox value={f.values.q} onChange={(v) => f.set("q", v)} />
          <Button variant="outline" className="sm:hidden" onClick={() => setShowFilters((v) => !v)}>
            <ListFilter />
            Отбор{active ? ` · ${active}` : ""}
          </Button>
        </div>
        <div className={cn("flex-wrap items-center gap-2 sm:flex", showFilters ? "grid grid-cols-2" : "hidden")}>
          <FilterSelect label="Решение" all="Все решения" value={f.values.decision} onChange={(v) => f.set("decision", v)} options={decisions.map((d) => ({ value: d, label: decisionLabel[d], dot: decisionColor[d] }))} />
          <FilterSelect label="Статус" all="Любой статус" value={f.values.status} onChange={(v) => f.set("status", v)} options={statusOptions} />
          <FilterSelect label="Зона" all="Любая зона" value={f.values.zone} onChange={(v) => f.set("zone", v)} options={zoneOptions} />
          <FilterSelect label="Находки" all="Любые находки" value={f.values.class} onChange={(v) => f.set("class", v)} options={classes.map((c) => ({ value: c, label: classLabel[c] }))} />
          {user.role !== "lead" && <FilterSelect label="Команда" all="Все команды" value={f.values.team} onChange={(v) => f.set("team", v)} options={opts(facets?.teams)} />}
          <FilterSelect label="Проект" all="Все проекты" value={f.values.project} onChange={(v) => f.set("project", v)} options={opts(facets?.projects)} />
          <FilterSelect label="Ключ" all="Все ключи" value={f.values.key_id} onChange={(v) => f.set("key_id", v)} options={(facets?.keys ?? []).map((k) => ({ value: k.value, label: k.label || k.value }))} />
          <FilterSelect label="Модель" all="Все модели" value={f.values.model} onChange={(v) => f.set("model", v)} options={opts(facets?.models)} />
          <FilterSelect label="Поставщик" all="Все поставщики" value={f.values.provider} onChange={(v) => f.set("provider", v)} options={opts(facets?.providers)} />
          <TagFilter keys={facets?.tag_keys ?? []} onAdd={f.addTag} />
        </div>
        {active > 0 && (
          <div className="flex flex-wrap items-center gap-1.5">
            {fields
              .filter((k) => f.values[k])
              .map((k) => (
                <Chip key={k} onRemove={() => f.set(k, "")}>
                  {chipText[k](f.values[k])}
                </Chip>
              ))}
            {f.tags.map((t) => (
              <Chip key={t} onRemove={() => f.removeTag(t)}>
                Метка: {t}
              </Chip>
            ))}
            <button type="button" onClick={f.reset} className="ml-1 text-12 text-muted-foreground hover:text-foreground hover:underline">
              Сбросить всё
            </button>
          </div>
        )}
        {f.view === "requests" ? <Requests filter={filter} filtered={active > 0} onOpen={setSelected} /> : <Sessions filter={filter} filtered={active > 0} onOpen={setSession} />}
      </div>
      <RequestSheet
        row={selected}
        onClose={() => setSelected(null)}
        onSession={(id) => {
          setSelected(null);
          setSession(id);
        }}
        onTag={(t) => {
          setSelected(null);
          f.addTag(t);
        }}
      />
      <SessionSheet
        id={session}
        onClose={() => setSession("")}
        onStep={(s) => {
          setSession("");
          setSelected(s);
        }}
      />
    </Page>
  );
}

// SearchBox — поиск по идентификатору запроса; отбор меняется после паузы в наборе.
function SearchBox({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  useEffect(() => {
    if (text.trim() === value) return;
    const t = setTimeout(() => onChange(text.trim()), 350);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [text]);
  return (
    <div className="relative min-w-[180px] flex-1 sm:max-w-[320px]">
      <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <Input aria-label="Поиск по идентификатору" placeholder="Идентификатор запроса" value={text} onChange={(e) => setText(e.target.value)} className="w-full pl-8 pr-8 font-mono text-12" />
      {text && (
        <button type="button" aria-label="Очистить" onClick={() => setText("")} className="absolute right-1.5 top-1/2 inline-flex size-6 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-accent">
          <X className="size-3.5" />
        </button>
      )}
    </div>
  );
}

function TagFilter({ keys, onAdd }: { keys: string[]; onAdd: (tag: string) => void }) {
  const [open, setOpen] = useState(false);
  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  const k = key || keys[0] || "";
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      className="w-[260px]"
      trigger={
        <Button variant="outline" className="font-normal">
          <Tag className="text-muted-foreground" />
          Метка
        </Button>
      }
    >
      {keys.length === 0 ? (
        <p className="text-13 text-muted-foreground">Меток пока нет. Клиент передаёт их заголовком X-Uzel-Tags: «env=prod,agent=review».</p>
      ) : (
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (!k) return;
            onAdd(value.trim() ? `${k}=${value.trim()}` : k);
            setValue("");
            setOpen(false);
          }}
        >
          <div className="text-12 text-muted-foreground">Запросы с меткой из заголовка X-Uzel-Tags</div>
          <FilterSelect label="Ключ метки" value={k} onChange={setKey} options={keys.map((v) => ({ value: v, label: v }))} className="w-full" />
          <Input aria-label="Значение метки" placeholder="Значение; пусто — любое" value={value} onChange={(e) => setValue(e.target.value)} className="w-full" maxLength={64} />
          <Button type="submit" className="w-full">
            Добавить в отбор
          </Button>
        </form>
      )}
    </Popover>
  );
}

const cols = "grid-cols-[132px_104px_minmax(0,1fr)_minmax(0,1.3fr)_64px_84px_84px_76px]";

function useIsWide() {
  const [wide, setWide] = useState(() => window.matchMedia("(min-width: 1024px)").matches);
  useEffect(() => {
    const m = window.matchMedia("(min-width: 1024px)");
    const on = () => setWide(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return wide;
}

// Requests — журнал запросов. В документе находятся только видимые строки;
// следующая страница запрашивается по курсору, когда до конца остаётся мало строк.
function Requests({ filter, filtered, onOpen }: { filter: Filter; filtered: boolean; onOpen: (r: JournalItem) => void }) {
  const q = useInfiniteQuery({
    queryKey: ["journal", filter],
    queryFn: ({ pageParam }) => analyticsApi.journal(filter, pageParam),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    placeholderData: keepPreviousData,
  });
  const rows = useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data]);
  const wide = useIsWide();
  const box = useRef<HTMLDivElement>(null);
  const rowHeight = wide ? 44 : 88;
  const count = rows.length + (q.hasNextPage ? 1 : 0);
  const v = useVirtualizer({ count, getScrollElement: () => box.current, estimateSize: () => rowHeight, overscan: 12 });
  const items = v.getVirtualItems();
  const lastIndex = items.length ? items[items.length - 1].index : 0;

  useEffect(() => {
    v.measure();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rowHeight]);
  useEffect(() => {
    if (lastIndex >= rows.length - 25 && q.hasNextPage && !q.isFetchingNextPage) q.fetchNextPage();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lastIndex, rows.length, q.hasNextPage, q.isFetchingNextPage]);
  // Новый отбор — список с начала.
  const key = JSON.stringify(filter);
  useEffect(() => {
    box.current?.scrollTo({ top: 0 });
  }, [key]);

  return (
    <>
      <ErrorNote>{q.error instanceof Error ? q.error.message : ""}</ErrorNote>
      <div className="chart-rise overflow-hidden rounded-xl border border-border bg-card">
        <div className={cn("hidden gap-3 border-b border-border px-4 py-2 text-12 text-muted-foreground lg:grid", cols)}>
          <span>Время</span>
          <span>Решение</span>
          <span>Ключ</span>
          <span>Модель</span>
          <span className="text-right">Ответ</span>
          <span className="text-right">Токены</span>
          <span className="text-right">Стоимость</span>
          <span className="text-right">Время</span>
        </div>
        {q.isLoading ? (
          <div className="space-y-2 p-4">
            {Array.from({ length: 10 }, (_, i) => (
              <Skel key={i} className="h-7" />
            ))}
          </div>
        ) : rows.length === 0 ? (
          <EmptyState icon={<ScrollText />} title="Записей нет" hint={filtered ? "Под выбранные условия ничего не подходит. Измените отбор или период." : "За этот период запросов не было."} />
        ) : (
          <div ref={box} className={cn("overflow-y-auto overscroll-contain transition-opacity", q.isPlaceholderData && "opacity-60")} style={{ height: "max(420px, calc(100dvh - 330px))" }}>
            <div className="relative" style={{ height: v.getTotalSize() }}>
              {items.map((it) => {
                const r = rows[it.index];
                return (
                  <div key={it.key} className="absolute inset-x-0 top-0 border-b border-border-soft" style={{ height: it.size, transform: `translateY(${it.start}px)` }}>
                    {r ? (
                      <RequestRow r={r} onOpen={onOpen} />
                    ) : (
                      <div className="flex h-full items-center justify-center gap-2 text-12 text-muted-foreground">
                        <Spinner /> Загружаются следующие записи
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        )}
        {rows.length > 0 && (
          <div className="flex items-center gap-2 border-t border-border px-4 py-2 text-12 text-muted-foreground">
            <span>
              Загружено {num(rows.length)} {plural(rows.length, "запись", "записи", "записей")}
            </span>
            {q.isFetchingNextPage && <Spinner className="size-3" />}
            <span className="ml-auto">{q.hasNextPage ? "Прокрутите вниз, чтобы загрузить ещё" : "Это все записи за период"}</span>
          </div>
        )}
      </div>
    </>
  );
}

function RequestRow({ r, onOpen }: { r: JournalItem; onOpen: (r: JournalItem) => void }) {
  return (
    <button type="button" onClick={() => onOpen(r)} className="block h-full w-full px-4 text-left transition-colors hover:bg-accent/60 focus-visible:bg-accent/60 focus-visible:outline-none">
      <div className={cn("hidden h-full items-center gap-3 text-13 lg:grid", cols)}>
        <span className="tabular-nums text-muted-foreground">{fmtDateTime(r.time)}</span>
        <span>
          <DecisionPill decision={r.decision} />
        </span>
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate">{r.key_name || "—"}</span>
          {r.session && <Workflow className="size-3 shrink-0 text-muted-foreground" aria-label="Запрос в составе сеанса" />}
        </span>
        <ModelPath r={r} />
        <span className={cn("text-right tabular-nums", r.status >= 500 ? "text-block" : r.status >= 400 ? "text-waiting" : "text-muted-foreground")}>{r.status}</span>
        <span className="text-right tabular-nums">{num(r.tokens_in + r.tokens_out)}</span>
        <span className="text-right tabular-nums">{rub(r.cost)}</span>
        <span className="text-right tabular-nums text-muted-foreground">{duration(r.duration_ms)}</span>
      </div>
      <div className="flex h-full flex-col justify-center gap-1 lg:hidden">
        <div className="flex items-center gap-2">
          <DecisionPill decision={r.decision} />
          {r.status >= 400 && <Pill tone={r.status >= 500 ? "red" : "orange"}>{r.status}</Pill>}
          {r.session && <Workflow className="size-3 text-muted-foreground" />}
          <span className="ml-auto text-12 tabular-nums text-muted-foreground">{fmtDateTime(r.time)}</span>
        </div>
        <div className="flex items-center gap-2 text-13">
          <span className="min-w-0 flex-1 truncate font-medium">{r.key_name || "—"}</span>
          <span className="tabular-nums text-muted-foreground">{rub(r.cost)}</span>
        </div>
        <div className="text-12 text-muted-foreground">
          <ModelPath r={r} />
        </div>
      </div>
    </button>
  );
}

function ModelPath({ r }: { r: JournalItem }) {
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

function Item({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-12 text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 break-words">{value}</dd>
    </div>
  );
}

// useLast держит последнее значение, пока карточка закрывается.
function useLast<T>(value: T | null) {
  const [last, setLast] = useState(value);
  useEffect(() => {
    if (value) setLast(value);
  }, [value]);
  return value ?? last;
}

function RequestSheet({ row, onClose, onSession, onTag }: { row: JournalItem | null; onClose: () => void; onSession: (id: string) => void; onTag: (tag: string) => void }) {
  const r = useLast(row);
  const tags = Object.entries(r?.tags ?? {});
  const overhead = r && r.upstream_ms ? Math.max(r.duration_ms - r.upstream_ms, 0) : 0;
  return (
    <Sheet open={!!row} onOpenChange={(v) => !v && onClose()} title="Запрос" description={r ? fmtDateTime(r.time) : undefined}>
      {r && (
        <div className="space-y-5">
          <div className="flex flex-wrap items-center gap-1.5">
            <DecisionPill decision={r.decision} />
            <Pill tone={r.status >= 500 ? "red" : r.status >= 400 ? "orange" : "muted"}>Ответ {r.status}</Pill>
            {r.fallback && <Pill tone="orange">Резервная модель</Pill>}
            {r.breaker_open && <Pill tone="purple">Модель была отключена</Pill>}
            {r.stream && <Pill>Поток</Pill>}
            <Pill>{r.api === "anthropic" ? "API Anthropic" : "API OpenAI"}</Pill>
            <Pill>Политика v{r.policy_version}</Pill>
          </div>
          <dl className="grid grid-cols-1 gap-x-6 gap-y-3 text-13 sm:grid-cols-2">
            <Item label="Причина решения" value={reasonLabel(r.reason)} />
            {r.error && <Item label="Отказ" value={errorLabel(r.error)} />}
            <Item label="Ключ" value={r.key_name || "—"} />
            <Item label="Владелец" value={[r.owner, r.team, r.project].filter(Boolean).join(" · ") || "—"} />
            <Item label="Запрошенная модель" value={r.model_requested || "—"} />
            <Item label="Ответила модель" value={r.model_used ? `${r.model_used} (${r.zone === "local" ? "локальная" : "внешняя"})` : "—"} />
            {r.provider && <Item label="Поставщик" value={r.provider} />}
            <Item label="Токены" value={`${num(r.tokens_in)} на входе, ${num(r.tokens_out)} на выходе`} />
            <Item label="Стоимость" value={rub(r.cost)} />
          </dl>
          <div>
            <div className="mb-2 text-13 font-medium">Время</div>
            <Timing total={r.duration_ms} upstream={r.upstream_ms ?? 0} overhead={overhead} ttfb={r.stream ? r.ttfb_ms : undefined} />
          </div>
          {(r.session || tags.length > 0) && (
            <div className="space-y-3">
              {r.session && (
                <div>
                  <div className="mb-1.5 text-13 font-medium">Сеанс агента</div>
                  <button type="button" onClick={() => onSession(r.session!)} className="group flex w-full items-center gap-2 rounded-lg border border-border px-3 py-2 text-left text-13 transition-colors hover:border-brand/40 hover:bg-accent/60">
                    <GitBranch className="size-3.5 shrink-0 text-muted-foreground" />
                    <span className="min-w-0 flex-1 truncate font-mono text-12">{r.session}</span>
                    <span className="text-12 text-muted-foreground group-hover:text-foreground">Цепочка шагов</span>
                    <ArrowRight className="size-3.5 text-muted-foreground" />
                  </button>
                </div>
              )}
              {tags.length > 0 && (
                <div>
                  <div className="mb-1.5 text-13 font-medium">Метки</div>
                  <div className="flex flex-wrap gap-1.5">
                    {tags.map(([k, v]) => (
                      <Tooltip key={k} content="Отобрать запросы с этой меткой">
                        <button type="button" onClick={() => onTag(`${k}=${v}`)} className="inline-flex h-6 items-center rounded-md bg-accent px-2 font-mono text-11 hover:bg-tint">
                          <span className="text-muted-foreground">{k}=</span>
                          {v}
                        </button>
                      </Tooltip>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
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
          <div className="flex items-center gap-2 rounded-lg bg-accent/60 px-3 py-1.5">
            <span className="min-w-0 flex-1 truncate font-mono text-11 text-muted-foreground">{r.id}</span>
            <CopyButton text={r.id} label="Скопировать идентификатор" />
          </div>
        </div>
      )}
    </Sheet>
  );
}

// Timing — из чего сложилось время запроса: работа шлюза и ожидание модели.
function Timing({ total, upstream, overhead, ttfb }: { total: number; upstream: number; overhead: number; ttfb?: number }) {
  const share = total > 0 && upstream > 0 ? (overhead / total) * 100 : 0;
  return (
    <div className="space-y-2 text-13">
      {upstream > 0 && (
        <div className="flex h-2 overflow-hidden rounded-full bg-accent">
          <div className="bar-grow h-full bg-local" style={{ width: `${Math.max(share, 1.5)}%` }} />
          <div className="h-full flex-1 bg-external/70" />
        </div>
      )}
      <dl className="grid grid-cols-2 gap-x-6 gap-y-2">
        <Item label="Всего" value={duration(total)} />
        {upstream > 0 && <Item label="Ожидание модели" value={<Dot color="var(--external)">{duration(upstream)}</Dot>} />}
        {upstream > 0 && <Item label="Добавлено шлюзом" value={<Dot color="var(--local)">{fmt.ms(overhead)}</Dot>} />}
        {ttfb ? <Item label="До первого байта" value={fmt.ms(ttfb)} /> : null}
      </dl>
    </div>
  );
}

function Dot({ color, children }: { color: string; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span className="size-2 rounded-sm" style={{ background: color }} />
      {children}
    </span>
  );
}

// Sessions — сеансы агентов: запросы с одним значением заголовка X-Uzel-Session.
function Sessions({ filter, filtered, onOpen }: { filter: Filter; filtered: boolean; onOpen: (id: string) => void }) {
  const q = useInfiniteQuery({
    queryKey: ["sessions", filter],
    queryFn: ({ pageParam }) => analyticsApi.sessions(filter, pageParam),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    placeholderData: keepPreviousData,
  });
  const rows = useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data]);
  const more = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = more.current;
    if (!el) return;
    const io = new IntersectionObserver((e) => e[0].isIntersecting && q.hasNextPage && !q.isFetchingNextPage && q.fetchNextPage(), { rootMargin: "400px" });
    io.observe(el);
    return () => io.disconnect();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q.hasNextPage, q.isFetchingNextPage, rows.length]);
  const maxSteps = Math.max(...rows.map((s) => s.steps), 1);

  return (
    <>
      <ErrorNote>{q.error instanceof Error ? q.error.message : ""}</ErrorNote>
      {q.isLoading ? (
        <div className="space-y-2">
          {Array.from({ length: 6 }, (_, i) => (
            <Skel key={i} className="h-[72px] rounded-xl" />
          ))}
        </div>
      ) : rows.length === 0 ? (
        <div className="rounded-xl border border-border bg-card">
          <EmptyState icon={<Workflow />} title="Сеансов нет" hint={filtered ? "Под выбранные условия ничего не подходит." : "Сеанс появится, когда агент пришлёт несколько запросов с одним заголовком X-Uzel-Session."} />
        </div>
      ) : (
        <div className={cn("space-y-2 transition-opacity", q.isPlaceholderData && "opacity-60")}>
          {rows.map((s, i) => (
            <SessionRow key={s.id} s={s} maxSteps={maxSteps} index={Math.min(i, 12)} onOpen={onOpen} />
          ))}
          <div ref={more} className="flex h-10 items-center justify-center text-12 text-muted-foreground">
            {q.isFetchingNextPage ? <Spinner /> : !q.hasNextPage && "Это все сеансы за период"}
          </div>
        </div>
      )}
    </>
  );
}

function SessionRow({ s, maxSteps, index, onOpen }: { s: AgentSession; maxSteps: number; index: number; onOpen: (id: string) => void }) {
  return (
    <button type="button" onClick={() => onOpen(s.id)} className="chart-rise lift block w-full rounded-xl border border-border bg-card px-4 py-3 text-left hover:border-brand/40" style={{ "--i": index } as React.CSSProperties}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Workflow className="size-3.5 shrink-0 text-muted-foreground" />
        <span className="min-w-0 max-w-full truncate font-mono text-12 font-medium">{s.id}</span>
        {s.decision && <DecisionPill decision={s.decision} />}
        {s.errors > 0 && (
          <Pill tone="red">
            {s.errors} {plural(s.errors, "сбой", "сбоя", "сбоев")}
          </Pill>
        )}
        <span className="ml-auto text-12 tabular-nums text-muted-foreground">{fmtDateTime(s.started)}</span>
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-x-5 gap-y-1 text-13">
        <span className="flex items-center gap-2">
          <span className="tabular-nums">
            {s.steps} {plural(s.steps, "шаг", "шага", "шагов")}
          </span>
          <span className="h-1.5 w-16 overflow-hidden rounded-full bg-accent">
            <span className="bar-grow block h-full rounded-full bg-brand" style={{ width: `${(s.steps / maxSteps) * 100}%` }} />
          </span>
        </span>
        <span className="tabular-nums text-muted-foreground">{duration(new Date(s.last).getTime() - new Date(s.started).getTime() || s.duration_ms)}</span>
        <span className="tabular-nums text-muted-foreground">{fmt.short(s.tokens_in + s.tokens_out)} ток.</span>
        <span className="tabular-nums">{rub(s.cost)}</span>
        <span className="min-w-0 flex-1 truncate text-right text-12 text-muted-foreground">{[s.key_name, s.team, ...(s.models ?? [])].filter(Boolean).join(" · ")}</span>
      </div>
    </button>
  );
}

function SessionSheet({ id, onClose, onStep }: { id: string; onClose: () => void; onStep: (s: SessionStep) => void }) {
  const shown = useLast(id || null) ?? "";
  const q = useQuery({ queryKey: ["session", shown], queryFn: () => analyticsApi.session(shown), enabled: !!shown });
  const d = q.data;
  const start = d ? new Date(d.started).getTime() : 0;
  const wall = Math.max(d?.wall_ms ?? 0, 1);
  return (
    <Sheet className="sm:max-w-[620px]" open={!!id} onOpenChange={(v) => !v && onClose()} title="Сеанс агента" description={shown}>
      <ErrorNote>{q.error instanceof Error ? q.error.message : ""}</ErrorNote>
      {q.isLoading && <Skel className="h-64" />}
      {d && (
        <div className="space-y-5">
          <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-13 sm:grid-cols-4">
            <Item label="Шагов" value={num(d.steps.length)} />
            <Item label="Длительность" value={duration(d.wall_ms)} />
            <Item label="Токены" value={fmt.short(d.total.tokens_in + d.total.tokens_out)} />
            <Item label="Стоимость" value={rub(d.total.cost)} />
          </dl>
          <div className="flex flex-wrap gap-1.5">
            {decisions.map((k) => {
              const n = d.steps.filter((s) => s.decision === k).length;
              return n ? (
                <Pill key={k}>
                  <span className="size-1.5 rounded-full" style={{ background: decisionColor[k] }} />
                  {decisionLabel[k]}: {n}
                </Pill>
              ) : null;
            })}
            {d.total.errors > 0 && <Pill tone="red">Сбои: {d.total.errors}</Pill>}
          </div>
          {d.truncated && <p className="text-12 text-muted-foreground">Показаны первые {d.steps.length} шагов сеанса.</p>}
          <div>
            <div className="mb-2 flex items-center text-13 font-medium">
              Цепочка шагов
              <span className="ml-auto text-12 font-normal text-muted-foreground">полоса — место шага во времени сеанса</span>
            </div>
            <ol className="relative">
              <span className="absolute bottom-3 left-[11px] top-3 w-px bg-border" />
              {d.steps.map((s, i) => {
                const offset = ((new Date(s.time).getTime() - start) / wall) * 100;
                const width = (s.duration_ms / wall) * 100;
                const color = s.decision ? decisionColor[s.decision] : "var(--disabled)";
                return (
                  <li key={s.id} className="chart-rise relative" style={{ "--i": Math.min(i, 20) } as React.CSSProperties}>
                    {i > 0 && s.gap_ms > 1000 && <div className="py-0.5 pl-9 text-11 text-muted-foreground">пауза {duration(s.gap_ms)}</div>}
                    <button type="button" onClick={() => onStep(s)} className="flex w-full items-start gap-3 rounded-lg py-1.5 pr-2 text-left transition-colors hover:bg-accent/60">
                      <span className="relative z-10 mt-0.5 flex size-[23px] shrink-0 items-center justify-center rounded-full border-2 bg-card text-11 tabular-nums" style={{ borderColor: color }}>
                        {i + 1}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-13">
                          <span className="truncate font-medium">{s.model_used || s.model_requested || "—"}</span>
                          <DecisionPill decision={s.decision} />
                          {s.status >= 400 && <Pill tone={s.status >= 500 ? "red" : "orange"}>{s.status}</Pill>}
                          {s.fallback && <Pill tone="orange">резерв</Pill>}
                          <span className="ml-auto tabular-nums text-muted-foreground">{duration(s.duration_ms)}</span>
                          <span className="w-16 text-right tabular-nums">{rub(s.cost)}</span>
                        </span>
                        <span className="mt-1.5 block h-1.5 rounded-full bg-accent">
                          <span className="bar-grow block h-full rounded-full" style={{ marginLeft: `${Math.min(offset, 99)}%`, width: `${Math.max(Math.min(width, 100 - Math.min(offset, 99)), 1)}%`, background: color }} />
                        </span>
                        <span className="mt-1 block truncate text-12 text-muted-foreground">
                          {reasonLabel(s.reason)}
                          {s.findings?.length ? ` · находок: ${s.findings.length}` : ""} · {num(s.tokens_in + s.tokens_out)} ток.
                        </span>
                      </span>
                    </button>
                  </li>
                );
              })}
            </ol>
          </div>
        </div>
      )}
    </Sheet>
  );
}
