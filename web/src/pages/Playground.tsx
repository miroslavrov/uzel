import { ArrowRight, Ban, Cloud, EyeOff, FlaskConical, Server, ShieldCheck, Sparkles } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { AnimatePresence, Button, Card, CopyButton, EmptyState, ErrorNote, Menu, Page, Pill, Section, Skeleton, Tabs, Textarea, Tooltip, motion } from "../components/kit";
import { api, type CheckFinding, type CheckResult, type DataClass, type Decision } from "../lib/api";
import { classLabel, decisionLabel, reasonLabel, ruleLabel } from "../lib/labels";
import { cn } from "../lib/utils";

const classColor: Record<DataClass, string> = {
  secret: "var(--block)",
  personal: "var(--mask)",
  internal: "var(--local)",
  document: "var(--waiting)",
};

const decisionView: Record<Decision, { icon: typeof Cloud; color: string; text: string }> = {
  external: { icon: Cloud, color: "var(--external)", text: "Чувствительных данных не найдено. Запрос уйдёт во внешнюю модель без изменений." },
  mask: { icon: EyeOff, color: "var(--mask)", text: "Найденные значения будут заменены метками. Внешняя модель увидит только метки, а в ответе значения вернутся на место." },
  local: { icon: Server, color: "var(--local)", text: "Запрос останется внутри контура: его обработает локальная модель." },
  block: { icon: Ban, color: "var(--block)", text: "Запрос будет отклонён. Клиент получит ошибку с названием сработавшего правила, но без самих данных." },
};

const noteText: Record<string, string> = {
  mask_failed: "Политика требует маскирования, но безопасно заменить найденное нельзя, поэтому запрос остаётся в локальной зоне.",
  local_only: "Установка работает в режиме «только локальные модели»: наружу запросы не уходят.",
  no_local_model: "Локальная модель в политике не выбрана: запрос, адресованный внешней модели, будет отклонён.",
};

// Примеры составлены из заведомо ненастоящих значений.
const samples: { label: string; text: string }[] = [
  { label: "Обычный вопрос по коду", text: "Перепиши функцию так, чтобы она не делала лишних запросов к базе:\n\nfunc Load(ids []int) ([]User, error) {\n  for _, id := range ids { db.Get(id) }\n}" },
  { label: "Ключ в конфигурации", text: "Почему не работает подключение?\n\nAWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\nDATABASE_URL=postgres://billing:S3cretPassw0rd@db.internal:5432/billing" },
  { label: "Персональные данные", text: "Составь письмо клиенту. Данные: Иванов Иван, ИНН 500100732259, СНИЛС 112-233-445 95, телефон +7 912 345-67-89, карта 4276 3800 1234 5679." },
  { label: "Внутренние сведения", text: "Что нового по проекту Гранит? Нужна сводка по задачам из репозитория git.corp.example.ru/platform/billing." },
];

// Текст режется на куски по границам срабатываний; пересекающиеся срабатывания объединяются в один кусок.
function split(text: string, findings: CheckFinding[]) {
  const spans = findings
    .filter((f) => f.end > f.start)
    .sort((a, b) => a.start - b.start)
    .reduce<{ start: number; end: number; items: CheckFinding[] }[]>((acc, f) => {
      const last = acc[acc.length - 1];
      if (last && f.start < last.end) {
        last.end = Math.max(last.end, f.end);
        last.items.push(f);
      } else acc.push({ start: f.start, end: f.end, items: [f] });
      return acc;
    }, []);
  const parts: { text: string; items?: CheckFinding[] }[] = [];
  let at = 0;
  for (const s of spans) {
    if (s.start > at) parts.push({ text: text.slice(at, s.start) });
    parts.push({ text: text.slice(s.start, s.end), items: s.items });
    at = s.end;
  }
  if (at < text.length) parts.push({ text: text.slice(at) });
  return parts;
}

function Highlighted({ text, findings, active, onHover }: { text: string; findings: CheckFinding[]; active: CheckFinding | null; onHover: (f: CheckFinding | null) => void }) {
  const parts = useMemo(() => split(text, findings), [text, findings]);
  return (
    <pre className="max-h-[420px] overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-wash p-3 font-mono text-12 leading-relaxed">
      {parts.map((p, i) => {
        if (!p.items) return <span key={i}>{p.text}</span>;
        const f = p.items[0];
        const color = classColor[f.class];
        const on = !!active && p.items.includes(active);
        return (
          <Tooltip key={i} content={p.items.map((x) => `${classLabel[x.class]}: ${ruleLabel(x.rule)}`).join("; ")}>
            <mark
              tabIndex={0}
              onMouseEnter={() => onHover(f)}
              onMouseLeave={() => onHover(null)}
              className="rounded px-0.5 text-foreground outline-none transition-shadow focus-visible:ring-2 focus-visible:ring-ring"
              style={{ background: `color-mix(in srgb, ${color} ${on ? 38 : 20}%, transparent)`, boxShadow: `inset 0 -2px 0 ${color}${on ? `, 0 0 0 2px color-mix(in srgb, ${color} 45%, transparent)` : ""}` }}
            >
              {p.text}
            </mark>
          </Tooltip>
        );
      })}
    </pre>
  );
}

// В тексте после маскирования метки вида [[ИНН_1]] выделяются, чтобы было видно, что именно заменено.
function Masked({ text }: { text: string }) {
  const parts = text.split(/(\[\[[^\]\n]{1,40}\]\])/g);
  return (
    <pre className="max-h-[420px] overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-wash p-3 font-mono text-12 leading-relaxed">
      {parts.map((p, i) =>
        i % 2 ? (
          <span key={i} className="rounded bg-[color-mix(in_srgb,var(--mask)_18%,transparent)] px-0.5 font-medium text-mask">
            {p}
          </span>
        ) : (
          <span key={i}>{p}</span>
        ),
      )}
    </pre>
  );
}

function Step({ done, color, title, children, last }: { done: boolean; color?: string; title: string; children?: ReactNode; last?: boolean }) {
  return (
    <li className="relative flex gap-3 pb-4 last:pb-0">
      {!last && <span className="absolute left-[7px] top-4 h-full w-px bg-border" />}
      <span className="relative mt-0.5 size-[15px] shrink-0 rounded-full border-2 bg-card" style={{ borderColor: done ? (color ?? "var(--brand)") : "var(--border)" }} />
      <div className="min-w-0 text-13">
        <div className="font-medium">{title}</div>
        {children && <div className="mt-0.5 text-muted-foreground">{children}</div>}
      </div>
    </li>
  );
}

// Playground — проверка текста без отправки модели: что найдёт шлюз и как поступит с таким запросом.
export function Playground() {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // Результат хранится вместе с текстом, к которому относится: правка поля не сдвигает подсветку.
  const [result, setResult] = useState<{ text: string; res: CheckResult } | null>(null);
  const [active, setActive] = useState<CheckFinding | null>(null);
  const [view, setView] = useState<"source" | "masked">("source");

  const run = async (value = text) => {
    if (!value.trim()) return;
    setBusy(true);
    setError("");
    try {
      const res = await api.check(value);
      setResult({ text: value, res });
      setView("source");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const res = result?.res;
  const d = res ? decisionView[res.decision] : null;
  const stale = !!result && result.text !== text;
  const byClass = useMemo(() => {
    const m = new Map<DataClass, CheckFinding[]>();
    for (const f of res?.findings ?? []) m.set(f.class, [...(m.get(f.class) ?? []), f]);
    return [...m.entries()];
  }, [res]);
  const size = new Blob([text]).size;

  return (
    <Page
      wide
      title="Проверка запроса"
      description="Вставьте текст и посмотрите, что шлюз сделает с таким запросом: какие данные найдёт, какое правило сработает и куда запрос пойдёт. Текст проверяется и сразу забывается: он не отправляется моделям и не сохраняется, в перечень действий попадает только факт проверки."
    >
      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Card className="p-4">
          <div className="mb-2 flex items-center gap-2">
            <span className="text-13 font-medium">Текст запроса</span>
            <Menu
              align="end"
              trigger={
                <Button variant="ghost" size="sm" className="ml-auto text-muted-foreground">
                  <Sparkles /> Примеры
                </Button>
              }
              items={samples.map((s) => ({
                label: s.label,
                onSelect: () => {
                  setText(s.text);
                  run(s.text);
                },
              }))}
            />
          </div>
          <Textarea
            aria-label="Текст запроса"
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if ((e.ctrlKey || e.metaKey) && e.key === "Enter") run();
            }}
            spellCheck={false}
            placeholder="Вставьте сюда запрос, фрагмент кода или файла настроек…"
            className="min-h-[280px] font-mono text-12 leading-relaxed"
          />
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <span className={cn("text-12 tabular-nums text-muted-foreground", size > 256 * 1024 && "text-destructive")}>{size > 1024 ? `${(size / 1024).toFixed(1)} КБ` : `${size} Б`} из 256 КБ</span>
            <span className="hidden text-12 text-muted-foreground sm:inline">· Ctrl+Enter — проверить</span>
            <div className="ml-auto flex gap-2">
              <Button
                variant="outline"
                disabled={!text && !result}
                onClick={() => {
                  setText("");
                  setResult(null);
                  setError("");
                }}
              >
                Очистить
              </Button>
              <Button busy={busy} disabled={!text.trim() || size > 256 * 1024} onClick={() => run()}>
                <ShieldCheck /> Проверить
              </Button>
            </div>
          </div>
          <ErrorNote className="mt-3">{error}</ErrorNote>
        </Card>

        <div className="min-w-0 space-y-4">
          {busy && !res ? (
            <Card className="space-y-3 p-4">
              <Skeleton className="h-6 w-48" />
              <Skeleton className="h-4 w-full" />
              <Skeleton className="h-4 w-2/3" />
              <Skeleton className="h-32 w-full" />
            </Card>
          ) : !res || !d ? (
            <Card>
              <EmptyState icon={<FlaskConical />} title="Результата пока нет" hint="Вставьте текст слева или выберите один из примеров. Проверка идёт по действующей политике и словарю организации." />
            </Card>
          ) : (
            <AnimatePresence mode="wait">
              <motion.div key={result!.text + res.decision} initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.2 }} className={cn("space-y-4 transition-opacity", stale && "opacity-60")}>
                <Card className="overflow-hidden">
                  <div className="flex items-start gap-3 p-4" style={{ background: `color-mix(in srgb, ${d.color} 9%, transparent)` }}>
                    <motion.div initial={{ scale: 0.6 }} animate={{ scale: 1 }} transition={{ type: "spring", stiffness: 400, damping: 18 }} className="flex size-10 shrink-0 items-center justify-center rounded-xl text-white" style={{ background: d.color }}>
                      <d.icon className="size-5" />
                    </motion.div>
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-16 font-semibold tracking-tight">{decisionLabel[res.decision]}</span>
                        {res.local_model && <Pill tone="green">{res.local_model}</Pill>}
                        <Pill>политика, версия {res.policy_version}</Pill>
                      </div>
                      <p className="mt-1 text-13 text-muted-foreground">{d.text}</p>
                      {res.note && <p className="mt-1.5 text-13">{noteText[res.note] ?? res.note}</p>}
                    </div>
                  </div>
                  <ol className="border-t border-border p-4">
                    <Step done title="Поиск данных" color={res.findings.length ? "var(--waiting)" : "var(--success)"}>
                      {res.findings.length ? `Срабатываний: ${res.findings.length}, классов данных: ${byClass.length}` : "Ничего не найдено"}
                    </Step>
                    <Step done title="Сработавшее правило" color={d.color}>
                      {reasonLabel(res.reason)}
                    </Step>
                    <Step done title="Решение политики" color={d.color} last>
                      <span className="inline-flex flex-wrap items-center gap-1.5">
                        {decisionLabel[res.policy_decision]}
                        {res.policy_decision !== res.decision && (
                          <>
                            <ArrowRight className="size-3" /> {decisionLabel[res.decision]}
                          </>
                        )}
                      </span>
                    </Step>
                  </ol>
                </Card>

                {stale && <p className="text-12 text-muted-foreground">Текст изменён после проверки. Результат относится к прежнему тексту.</p>}

                {res.findings.length > 0 && (
                  <Section title="Найденные данные">
                    <Card className="divide-y divide-border">
                      {byClass.map(([c, items]) => (
                        <div key={c} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-4 py-3">
                          <span className="flex items-center gap-2 text-13 font-medium">
                            <span className="size-2 rounded-full" style={{ background: classColor[c] }} />
                            {classLabel[c]}
                          </span>
                          <span className="flex flex-1 flex-wrap justify-end gap-1">
                            {items.map((f, i) => (
                              <button key={i} type="button" onMouseEnter={() => setActive(f)} onMouseLeave={() => setActive(null)} onFocus={() => setActive(f)} onBlur={() => setActive(null)} className="rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring">
                                <Pill className={cn("transition-colors", active === f && "bg-brand-tint text-foreground")}>
                                  {ruleLabel(f.rule)}
                                  {f.decoded && " · в закодированном виде"}
                                </Pill>
                              </button>
                            ))}
                          </span>
                        </div>
                      ))}
                    </Card>
                  </Section>
                )}

                <Section title="Текст">
                  {res.masked ? (
                    <Tabs
                      value={view}
                      onChange={setView}
                      items={[
                        { value: "source", label: "С подсветкой найденного", content: <Highlighted text={result!.text} findings={res.findings} active={active} onHover={setActive} /> },
                        {
                          value: "masked",
                          label: "После маскирования",
                          content: (
                            <div className="space-y-2">
                              <Masked text={res.masked} />
                              <div className="flex items-center justify-between gap-2">
                                <span className="text-12 text-muted-foreground">Именно этот текст получит внешняя модель.</span>
                                <CopyButton text={res.masked} size="sm" />
                              </div>
                            </div>
                          ),
                        },
                      ]}
                    />
                  ) : (
                    <Highlighted text={result!.text} findings={res.findings} active={active} onHover={setActive} />
                  )}
                </Section>
                <p className="text-12 text-muted-foreground">
                  Действия для классов данных и словарь организации задаются в разделе{" "}
                  <Link to="/policy" className="text-foreground underline underline-offset-2">
                    «Политика»
                  </Link>
                  .
                </p>
              </motion.div>
            </AnimatePresence>
          )}
        </div>
      </div>
    </Page>
  );
}
