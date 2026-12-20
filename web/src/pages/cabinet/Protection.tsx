import { Database, PiggyBank, ShieldAlert, Target } from "lucide-react";
import { useEffect, useState } from "react";
import { Button, Card, ErrorNote, Page, Pill, Row, Section } from "../../components/kit";
import { Loading } from "./ui";
import { api, cabinet, type CacheDay, type InjectAction, type Protection, type ReplyAction } from "../../lib/api";
import { useSession } from "../../lib/session";
import { useData } from "../../lib/useData";
import { fmtDay, num, percent, plural, rub } from "../../lib/utils";
import "./cabinet.css";
import { Checkbox, MultiSelect, Select, Stat, Switch, Tip, useAction } from "./ui";

const ttls = [
  { value: "60", label: "1 минута" },
  { value: "300", label: "5 минут" },
  { value: "900", label: "15 минут" },
  { value: "3600", label: "1 час" },
  { value: "21600", label: "6 часов" },
  { value: "86400", label: "24 часа" },
];
const replyActions: { value: ReplyAction; label: string; hint: string }[] = [
  { value: "pass", label: "Пропустить", hint: "находка только отмечается в журнале" },
  { value: "redact", label: "Заменить меткой", hint: "значение заменяется на «[скрыто: …]»" },
  { value: "cut", label: "Оборвать ответ", hint: "ответ останавливается на месте находки" },
];
const injectActions: { value: InjectAction; label: string; hint: string }[] = [
  { value: "mark", label: "Отметить в журнале", hint: "запрос идёт дальше" },
  { value: "local", label: "Направить в локальную зону", hint: "запрос не покидает контур" },
  { value: "block", label: "Отклонить запрос", hint: "модель не вызывается" },
];
const ttlLabel = (s: number) => ttls.find((t) => Number(t.value) === s)?.label ?? `${s} ${plural(s, "секунда", "секунды", "секунд")}`;

// ProtectionPage — кэш ответов, проверка ответа модели и защита от
// внедрения инструкций. Меняют администратор и офицер безопасности.
export function ProtectionPage() {
  const { can, user } = useSession();
  const write = can("policy.write");
  const view = useData(cabinet.protection, []);
  const models = useData(api.models, []);
  const keys = useData(api.keys, []);
  const [draft, setDraft] = useState<Protection | null>(null);
  const act = useAction();

  useEffect(() => {
    if (view.data) setDraft(view.data.protection);
  }, [view.data]);

  if (!view.data || !draft) {
    return (
      <Page title="Кэш и проверка ответов">
        <ErrorNote>{view.error}</ErrorNote>
        {!view.error && <Loading />}
      </Page>
    );
  }
  const dirty = JSON.stringify(draft) !== JSON.stringify(view.data.protection);
  const set = <K extends keyof Protection>(k: K, v: Partial<Protection[K]>) => setDraft({ ...draft, [k]: { ...draft[k], ...v } });
  const external = (models.data?.models ?? []).filter((m) => m.zone === "external");
  const liveKeys = (keys.data ?? []).filter((k) => !k.revoked_at);
  const save = () =>
    act.run(async () => {
      view.setData(await cabinet.saveProtection(view.data!.version, draft));
    });

  return (
    <Page
      title="Кэш и проверка ответов"
      description="Дополнительная защита на пути ответа. Всё выключено по умолчанию. Сбой любой из проверок ведёт к более строгому действию, а не к пропуску."
      actions={
        write && (
          <>
            <Button variant="outline" disabled={!dirty || act.busy} onClick={() => setDraft(view.data!.protection)}>
              Отменить
            </Button>
            <Button busy={act.busy} disabled={!dirty} onClick={save}>
              Сохранить
            </Button>
          </>
        )
      }
    >
      <ErrorNote>{act.error}</ErrorNote>
      {view.data.broken && (
        <div className="flex items-start gap-2.5 rounded-lg bg-block/10 px-3 py-2.5 text-13">
          <ShieldAlert className="mt-0.5 size-4 shrink-0 text-block" />
          Сохранённые настройки не читаются. Пока они не сохранены заново, действуют самые строгие: ответ с находкой обрывается, запрос с признаками внедрения отклоняется, кэш выключен.
        </div>
      )}

      <Section title="Кэш ответов" description="Повторный запрос, совпадающий с прежним до знака, получает запомненный ответ без обращения к модели и без расхода.">
        <Card className="divide-y divide-border">
          <Row label="Кэшировать ответы" hint={view.data.cache_available ? "Ответ хранится только в памяти Redis и исчезает по истечении срока. На диск и в журнал он не попадает." : "Redis не подключён: кэш работать не будет, запросы идут к модели как обычно."}>
            {!view.data.cache_available && <Pill tone="orange">Redis недоступен</Pill>}
            <Switch label="Кэшировать ответы" checked={draft.cache.enabled} onChange={(v) => set("cache", { enabled: v })} disabled={!write} />
          </Row>
          {draft.cache.enabled && (
            <>
              <Row label="Срок хранения" hint="Через это время ответ удаляется из памяти.">
                <Select label="Срок хранения" className="w-44" value={String(draft.cache.ttl_seconds)} onChange={(v) => set("cache", { ttl_seconds: Number(v) })} disabled={!write} options={ttls.some((t) => Number(t.value) === draft.cache.ttl_seconds) ? ttls : [...ttls, { value: String(draft.cache.ttl_seconds), label: ttlLabel(draft.cache.ttl_seconds) }]} />
              </Row>
              <div className="space-y-3 px-4 py-3.5">
                <div>
                  <div className="text-14">Для каких моделей и ключей</div>
                  <div className="mt-0.5 text-13 text-muted-foreground">Кэш действует для запроса, если в списке есть его модель или его ключ. Пока оба списка пусты, ничего не кэшируется.</div>
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className={write ? "" : "pointer-events-none opacity-60"}>
                    <MultiSelect label="Модели" value={draft.cache.models} onChange={(v) => set("cache", { models: v })} placeholder="Модели не выбраны" options={external.map((m) => ({ value: m.id, label: m.id }))} empty="Внешние модели не подключены" />
                  </div>
                  <div className={write ? "" : "pointer-events-none opacity-60"}>
                    <MultiSelect label="Ключи" value={draft.cache.keys} onChange={(v) => set("cache", { keys: v })} placeholder="Ключи не выбраны" options={liveKeys.map((k) => ({ value: k.id, label: k.name, hint: [k.owner, k.team].filter(Boolean).join(" · ") }))} empty="Ключей нет" />
                  </div>
                </div>
              </div>
              <Row label="Общий кэш для всех ключей" hint="Выключено: у каждого ключа своя память, ответ одного сотрудника другому не отдаётся. Включайте, только если ответы не зависят от того, кто спрашивает.">
                <Switch label="Общий кэш для всех ключей" checked={draft.cache.shared} onChange={(v) => set("cache", { shared: v })} disabled={!write} />
              </Row>
            </>
          )}
          <div className="px-4 py-3 text-12 text-muted-foreground">
            Ограничения, которые нельзя отключить: кэшируются только запросы с решением «внешняя модель» без единой находки. Запросы с маскированием, запросы в локальную зону и ответы резервной модели не кэшируются никогда. Отказ Redis на запросы не влияет.
          </div>
        </Card>
        <CacheStats days={view.data.cache_stats} />
      </Section>

      <Section title="Проверка ответа модели" description="Ответ внешней модели проверяется теми же жёсткими правилами, что и запрос. В журнал попадает только правило и место находки, без значения.">
        <Card className="divide-y divide-border">
          <Row label="Проверять ответы внешних моделей" hint="Потоковый ответ проверяется с придержанным хвостом: значение, разрезанное между частями потока, тоже будет найдено.">
            <Switch label="Проверять ответы внешних моделей" checked={draft.reply.enabled} onChange={(v) => set("reply", { enabled: v })} disabled={!write} />
          </Row>
          {draft.reply.enabled && (
            <>
              <Row label="Секрет в ответе" hint="Ключи доступа, токены, закрытые ключи.">
                <Select label="Секрет в ответе" className="w-56" value={draft.reply.secret} onChange={(v) => set("reply", { secret: v })} options={replyActions} disabled={!write} />
              </Row>
              <Row label="Персональные данные в ответе" hint="Паспорт, СНИЛС, ИНН, номер карты, телефон.">
                <Select label="Персональные данные в ответе" className="w-56" value={draft.reply.personal} onChange={(v) => set("reply", { personal: v })} options={replyActions} disabled={!write} />
              </Row>
            </>
          )}
        </Card>
      </Section>

      <Section title="Защита от внедрения инструкций" description="Результаты инструментов (содержимое файлов, страниц, ответы служб) могут содержать текст, который выдаёт себя за указание модели. Шлюз ищет такие признаки до отправки запроса.">
        <Card className="divide-y divide-border">
          <Row label="Проверять результаты инструментов" hint="Сообщения самого пользователя не проверяются: правила применяются только к результатам инструментов.">
            <Switch label="Проверять результаты инструментов" checked={draft.injection.enabled} onChange={(v) => set("injection", { enabled: v })} disabled={!write} />
          </Row>
          {draft.injection.enabled && (
            <Row label="Если признаки найдены" hint="Решение не может стать мягче того, что уже приняла политика.">
              <Select label="Если признаки найдены" className="w-64" value={draft.injection.action} onChange={(v) => set("injection", { action: v })} options={injectActions} disabled={!write} />
            </Row>
          )}
          <div className="px-4 py-3">
            <div className="mb-2 text-12 text-muted-foreground">Что считается признаком внедрения</div>
            <div className="flex flex-wrap gap-1">
              {view.data.injection_rules.map((r) => (
                <Tip key={r.name} text={`Правило ${r.name}`}>
                  <span>
                    <Pill>{r.title}</Pill>
                  </span>
                </Tip>
              ))}
            </div>
          </div>
        </Card>
      </Section>

      <Section title="Второй фактор входа" description="Любой пользователь может включить второй фактор в своём профиле. Здесь он делается обязательным для ролей с самыми широкими правами.">
        <Card className="space-y-3 p-4">
          {(["admin", "security"] as const).map((role) => (
            <Checkbox
              key={role}
              disabled={user.role !== "admin"}
              checked={draft.auth.totp_roles.includes(role)}
              onChange={(v) => set("auth", { totp_roles: v ? [...draft.auth.totp_roles, role] : draft.auth.totp_roles.filter((r) => r !== role) })}
            >
              Обязателен для роли «{role === "admin" ? "администратор" : "офицер безопасности"}»
              <span className="block text-12 text-muted-foreground">Пока пользователь с этой ролью не включит второй фактор, ему доступен только раздел «Профиль».</span>
            </Checkbox>
          ))}
          {user.role !== "admin" && <p className="text-12 text-muted-foreground">Требования к входу меняет только администратор.</p>}
        </Card>
      </Section>
    </Page>
  );
}

// CacheStats — показатели кэша за 30 дней. Шлюз считает только число
// попаданий, промахов и сэкономленную стоимость: содержимое в показатели не попадает.
function CacheStats({ days }: { days: CacheDay[] }) {
  if (days.length === 0) return <p className="mt-3 text-13 text-muted-foreground">Показатели появятся после первых запросов через кэш.</p>;
  const hits = days.reduce((s, d) => s + d.hits, 0);
  const misses = days.reduce((s, d) => s + d.misses, 0);
  const saved = days.reduce((s, d) => s + d.saved, 0);
  const byDay = new Map<string, { hits: number; misses: number }>();
  const byModel = new Map<string, { hits: number; misses: number; saved: number }>();
  for (const d of days) {
    const a = byDay.get(d.day) ?? { hits: 0, misses: 0 };
    byDay.set(d.day, { hits: a.hits + d.hits, misses: a.misses + d.misses });
    const m = byModel.get(d.model) ?? { hits: 0, misses: 0, saved: 0 };
    byModel.set(d.model, { hits: m.hits + d.hits, misses: m.misses + d.misses, saved: m.saved + d.saved });
  }
  // Ряд за 30 дней: дни без запросов остаются пустыми столбцами.
  const series = Array.from({ length: 30 }, (_, i) => {
    const day = new Date(Date.now() - (29 - i) * 864e5).toISOString().slice(0, 10);
    return [day, byDay.get(day) ?? { hits: 0, misses: 0 }] as const;
  });
  const max = Math.max(...series.map(([, v]) => v.hits + v.misses), 1);
  return (
    <div className="mt-4 space-y-3">
      <div className="stagger grid grid-cols-1 gap-3 sm:grid-cols-3">
        <Stat label="Доля попаданий" value={percent(hits, hits + misses)} hint={`${num(hits)} из ${num(hits + misses)} запросов`} icon={<Target />} tone="var(--brand)" />
        <Stat label="Ответов из кэша" value={num(hits)} hint="за 30 дней" icon={<Database />} tone="var(--local)" />
        <Stat label="Сэкономлено" value={rub(saved)} hint="стоимость запросов, не ушедших к модели" icon={<PiggyBank />} tone="var(--mask)" />
      </div>
      <Card className="p-4">
        <div className="mb-3 flex gap-4 text-12 text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full bg-local" /> из кэша
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full bg-tint" /> к модели
          </span>
        </div>
        <div className="flex h-24 items-end gap-[3px]">
          {series.map(([day, v], i) => (
            <Tip key={day} text={`${fmtDay(day)}: из кэша ${v.hits}, к модели ${v.misses}`}>
              <span tabIndex={0} className="grow flex min-w-0 flex-1 flex-col-reverse overflow-hidden rounded-[3px] outline-none focus-visible:ring-2 focus-visible:ring-ring/60" style={{ height: v.hits + v.misses === 0 ? 2 : `${Math.max(4, ((v.hits + v.misses) / max) * 100)}%`, background: "var(--accent)", animationDelay: `${i * 10}ms` }}>
                <span className="bg-local" style={{ flexGrow: v.hits }} />
                <span className="bg-tint" style={{ flexGrow: v.misses }} />
              </span>
            </Tip>
          ))}
        </div>
        <div className="mt-2 flex justify-between text-11 text-muted-foreground">
          <span>{fmtDay(series[0][0])}</span>
          <span>{fmtDay(series[series.length - 1][0])}</span>
        </div>
      </Card>
      <Card className="divide-y divide-border">
        {[...byModel.entries()].map(([model, v]) => (
          <div key={model} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-4 py-2.5 text-13">
            <span className="min-w-0 flex-1 truncate font-mono">{model}</span>
            <span className="text-muted-foreground">попаданий {percent(v.hits, v.hits + v.misses)}</span>
            <span className="tabular-nums">{rub(v.saved)}</span>
          </div>
        ))}
      </Card>
    </div>
  );
}
