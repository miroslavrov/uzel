import { ArrowDown, ArrowRight, ArrowUp, Boxes, Check, Plus, Server, X } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Button, Card, Confirm, Dialog, Empty, ErrorNote, Field, Input, Loading, Page, Pill, Row, Section, Select } from "../components/ui";
import { api, type Catalog, type CatalogModel, type Provider, type ProviderCheck, type Resilience } from "../lib/api";
import { Can, useSession } from "../lib/session";
import { useData } from "../lib/useData";
import { cn, rub } from "../lib/utils";

const zoneLabel = { local: "Локальная", external: "Внешняя" } as const;
const keyLabel: Record<Provider["key"], { text: string; tone: "green" | "orange" | "muted" }> = {
  panel: { text: "Ключ сохранён в панели", tone: "green" },
  env: { text: "Ключ из переменной окружения", tone: "green" },
  env_missing: { text: "Переменная с ключом пуста", tone: "orange" },
  none: { text: "Без ключа", tone: "muted" },
};
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function Models() {
  const admin = useSession().can("models.write");
  const status = useData(api.models, []);
  const catalog = useData(api.catalog, []);
  const [providerForm, setProviderForm] = useState<{ provider?: Provider } | null>(null);
  const [modelForm, setModelForm] = useState<{ model?: CatalogModel } | null>(null);
  const [dropProvider, setDropProvider] = useState<Provider | null>(null);
  const [dropModel, setDropModel] = useState<CatalogModel | null>(null);
  const [checks, setChecks] = useState<Record<string, ProviderCheck | "busy">>({});

  // Состояние моделей меняется само, без действий администратора.
  const reloadStatus = status.reload;
  useEffect(() => {
    const t = setInterval(reloadStatus, 5000);
    return () => clearInterval(t);
  }, [reloadStatus]);

  const c = catalog.data;
  const states = status.data?.states ?? {};
  const providerOf = (id: string) => c?.providers.find((p) => p.id === id);

  // Перечень сохраняется целиком: шлюз проверяет его как одно целое и
  // отклоняет запись, если перечень успел изменить другой администратор.
  const save = async (change: (c: Catalog) => Pick<Catalog, "providers" | "models">) => {
    const next = await api.saveCatalog({ version: c!.version, ...change(c!) });
    catalog.setData(next);
    status.reload();
  };

  const check = async (id: string) => {
    setChecks((s) => ({ ...s, [id]: "busy" }));
    try {
      const res = await api.checkProvider(id);
      setChecks((s) => ({ ...s, [id]: res }));
    } catch (e) {
      setChecks((s) => ({ ...s, [id]: { ok: false, error: message(e) } }));
    }
  };

  const failing = !!status.data?.models.some((m) => states[m.id] === "open");

  return (
    <Page
      wide
      title="Модели"
      description={
        c?.mode === "local_only"
          ? "Установка работает в режиме «только локальные модели»: внешние модели исключены из реестра."
          : "Поставщики, их модели и порядок перехода к резервной модели при сбое. Изменения действуют сразу на всех экземплярах шлюза, перезапуск не нужен."
      }
    >
      <ErrorNote>{catalog.error || status.error}</ErrorNote>
      {status.data && (
        <Card className="divide-y divide-border">
          <Row label="Состояние моделей" hint="Модель, которая несколько раз подряд не ответила, временно отключается, и запросы идут по её резервной цепочке. Показано состояние на экземпляре шлюза, который ответил панели.">
            <Pill tone={failing ? "red" : "green"}>{failing ? "Есть сбои" : "Сбоев нет"}</Pill>
          </Row>
          <Row label="Детектор внутренних документов" hint="Локальная модель оценивает тексты, в которых жёсткие правила ничего не нашли.">
            <Pill tone={status.data.detector ? "green" : "muted"}>{status.data.detector ? "Включён" : "Выключен"}</Pill>
          </Row>
          <Row
            label="Компонент исходящих соединений"
            hint="Внешние модели вызываются только через прокси со списком разрешённых адресов. Адрес нового внешнего поставщика нужно добавить и в этот список: он задаётся при запуске компонента и из панели намеренно не меняется."
          >
            <Pill tone={status.data.egress ? "green" : "muted"}>{status.data.egress ? "Подключён" : "Не используется"}</Pill>
          </Row>
        </Card>
      )}

      {!c ? (
        !catalog.error && <Loading />
      ) : (
        <>
          <Section
            title="Поставщики"
            description="Поставщик — это адрес API, совместимого с OpenAI, зона и ключ. Зона определяет, какие данные можно отправлять его моделям."
            actions={
              <Can perm="models.write">
                <Button variant="outline" onClick={() => setProviderForm({})}>
                  <Plus /> Добавить поставщика
                </Button>
              </Can>
            }
          >
            {c.providers.length === 0 ? (
              <Card>
                <Empty icon={<Server />} title="Поставщиков пока нет" hint="Добавьте поставщика, затем подключите его модели." />
              </Card>
            ) : (
              <div className="grid gap-3 lg:grid-cols-2">
                {c.providers.map((p) => {
                  const count = c.models.filter((m) => m.provider === p.id).length;
                  const res = checks[p.id];
                  return (
                    <Card key={p.id} className="flex flex-col p-4">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="min-w-0 flex-1 truncate text-14 font-medium">{p.name}</span>
                        {p.disabled && <Pill tone="orange">Отключён</Pill>}
                        <Pill tone={p.zone === "local" ? "green" : "blue"}>{zoneLabel[p.zone]}</Pill>
                      </div>
                      <div className="mt-1 break-all font-mono text-12 text-muted-foreground">{p.base_url}</div>
                      <div className="mt-3 flex flex-wrap items-center gap-1.5">
                        <Pill tone={keyLabel[p.key].tone}>{keyLabel[p.key].text}</Pill>
                        <Pill>{count ? `моделей: ${count}` : "моделей нет"}</Pill>
                      </div>
                      {res && res !== "busy" && (
                        <div className={cn("mt-3 text-12", res.ok ? "text-local" : "text-block")} role="status">
                          {res.ok ? `Поставщик отвечает${res.latency_ms !== undefined ? ` за ${res.latency_ms} мс` : ""}${res.note ? `: ${res.note}` : ""}` : (res.error ?? "Поставщик не отвечает")}
                        </div>
                      )}
                      <Can perm="models.write">
                        <div className="mt-4 flex flex-wrap gap-2">
                          <Button variant="outline" busy={res === "busy"} onClick={() => check(p.id)}>
                            Проверить связь
                          </Button>
                          <Button variant="outline" onClick={() => setProviderForm({ provider: p })}>
                            Изменить
                          </Button>
                          <Button variant="danger-outline" onClick={() => setDropProvider(p)}>
                            Удалить
                          </Button>
                        </div>
                      </Can>
                    </Card>
                  );
                })}
              </div>
            )}
          </Section>

          <Section
            title="Модели"
            description="У каждой модели своя резервная цепочка: к каким моделям и в каком порядке шлюз переходит при сбое. В цепочке могут быть модели того же или другого поставщика."
            actions={
              <Can perm="models.write">
                <Button onClick={() => setModelForm({})} disabled={c.providers.length === 0}>
                  <Plus /> Добавить модель
                </Button>
              </Can>
            }
          >
            {c.models.length === 0 ? (
              <Card>
                <Empty icon={<Boxes />} title="Модели не подключены" hint="Добавьте модель и укажите её поставщика." />
              </Card>
            ) : (
              <div className="grid gap-3 lg:grid-cols-2">
                {c.models.map((m) => {
                  const p = providerOf(m.provider);
                  const off = m.disabled || p?.disabled;
                  const st = states[m.id];
                  return (
                    <Card key={m.id} className="flex flex-col p-4">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="min-w-0 flex-1 truncate text-14 font-medium">{m.id}</span>
                        {off && <Pill tone="orange">{m.disabled ? "Отключена" : "Поставщик отключён"}</Pill>}
                        {!off && st === "open" && (
                          <Pill tone="red" className="cursor-help">
                            <span title="Модель несколько раз подряд не ответила. Шлюз не отправляет ей запросы и скоро проверит её снова.">Не отвечает</span>
                          </Pill>
                        )}
                        {!off && st === "half_open" && <Pill tone="orange">Проверяется</Pill>}
                        {!off && st === "closed" && <Pill tone="green">Работает</Pill>}
                        <Pill tone={p?.zone === "local" ? "green" : "blue"}>{p ? zoneLabel[p.zone] : "—"}</Pill>
                      </div>
                      <div className="mt-1 truncate text-12 text-muted-foreground">
                        {p?.name ?? m.provider}
                        {m.upstream_model && m.upstream_model !== m.id && <> · у поставщика: {m.upstream_model}</>}
                      </div>
                      <dl className="mt-4 grid grid-cols-2 gap-3 text-13">
                        <div>
                          <dt className="text-12 text-muted-foreground">Вход, за млн токенов</dt>
                          <dd className="mt-0.5 tabular-nums">{m.price_in ? rub(m.price_in) : "бесплатно"}</dd>
                        </div>
                        <div>
                          <dt className="text-12 text-muted-foreground">Выход, за млн токенов</dt>
                          <dd className="mt-0.5 tabular-nums">{m.price_out ? rub(m.price_out) : "бесплатно"}</dd>
                        </div>
                      </dl>
                      <div className="mt-3 flex flex-wrap items-center gap-1.5 text-12 text-muted-foreground">
                        {m.fallback?.length ? (
                          <>
                            При сбое
                            {m.fallback.map((f) => (
                              <span key={f} className="flex items-center gap-1.5">
                                <ArrowRight className="size-3" />
                                <Pill>{f}</Pill>
                              </span>
                            ))}
                          </>
                        ) : (
                          "Резервной цепочки нет: при сбое клиент получит ошибку."
                        )}
                      </div>
                      <Can perm="models.write">
                        <div className="mt-4 flex flex-wrap gap-2">
                          <Button variant="outline" onClick={() => setModelForm({ model: m })}>
                            Изменить
                          </Button>
                          <Button variant="danger-outline" onClick={() => setDropModel(m)}>
                            Удалить
                          </Button>
                        </div>
                      </Can>
                    </Card>
                  );
                })}
              </div>
            )}
          </Section>

          <ResilienceSection admin={admin} />

          <Dialog open={!!providerForm} onOpenChange={(v) => !v && setProviderForm(null)} title={providerForm?.provider ? `Поставщик ${providerForm.provider.name}` : "Новый поставщик"} wide>
            {providerForm && <ProviderForm catalog={c} provider={providerForm.provider} save={save} onDone={() => setProviderForm(null)} />}
          </Dialog>
          <Dialog open={!!modelForm} onOpenChange={(v) => !v && setModelForm(null)} title={modelForm?.model ? `Модель ${modelForm.model.id}` : "Новая модель"} wide>
            {modelForm && <ModelForm catalog={c} model={modelForm.model} save={save} onDone={() => setModelForm(null)} />}
          </Dialog>
          <Confirm
            open={!!dropProvider}
            onOpenChange={(v) => !v && setDropProvider(null)}
            title="Удалить поставщика?"
            body={
              c.models.some((m) => m.provider === dropProvider?.id)
                ? `У поставщика «${dropProvider?.name}» есть модели. Сначала удалите их или переведите к другому поставщику.`
                : `Поставщик «${dropProvider?.name}» и его сохранённый ключ будут удалены.`
            }
            confirm="Удалить"
            onConfirm={() => save((c) => ({ providers: c.providers.filter((p) => p.id !== dropProvider!.id), models: c.models }))}
          />
          <Confirm
            open={!!dropModel}
            onOpenChange={(v) => !v && setDropModel(null)}
            title="Удалить модель?"
            body={`Модель «${dropModel?.id}» перестанет принимать запросы сразу и будет убрана из резервных цепочек других моделей.`}
            confirm="Удалить"
            onConfirm={() =>
              save((c) => ({
                providers: c.providers,
                models: c.models.filter((m) => m.id !== dropModel!.id).map((m) => ({ ...m, fallback: m.fallback?.filter((f) => f !== dropModel!.id) })),
              }))
            }
          />
        </>
      )}
    </Page>
  );
}

type Save = (change: (c: Catalog) => Pick<Catalog, "providers" | "models">) => Promise<void>;

function Actions({ busy, onDone, label }: { busy: boolean; onDone: () => void; label: string }) {
  return (
    <div className="flex justify-end gap-2">
      <Button type="button" variant="outline" onClick={onDone}>
        Отмена
      </Button>
      <Button type="submit" busy={busy}>
        {label}
      </Button>
    </div>
  );
}

function CheckBox({ checked, onChange, label, hint }: { checked: boolean; onChange: (v: boolean) => void; label: string; hint?: string }) {
  return (
    <label className="flex items-start gap-2.5 text-13">
      <input type="checkbox" className="mt-0.5 size-4 accent-[var(--brand)]" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>
        {label}
        {hint && <span className="block text-12 text-muted-foreground">{hint}</span>}
      </span>
    </label>
  );
}

function ProviderForm({ catalog, provider, save, onDone }: { catalog: Catalog; provider?: Provider; save: Save; onDone: () => void }) {
  const [f, setF] = useState({
    id: provider?.id ?? "",
    name: provider?.name ?? "",
    zone: provider?.zone ?? ("external" as Provider["zone"]),
    base_url: provider?.base_url ?? "",
    api_key_env: provider?.api_key_env ?? "",
    api_key: "",
    clear_key: false,
    disabled: provider?.disabled ?? false,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const set = (k: "id" | "name" | "base_url" | "api_key_env" | "api_key") => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const hasModels = !!provider && catalog.models.some((m) => m.provider === provider.id);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const next = { ...f, key: provider?.key ?? ("none" as const) };
      await save((c) => ({ providers: provider ? c.providers.map((p) => (p.id === provider.id ? next : p)) : [...c.providers, next], models: c.models }));
      onDone();
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Название">
          <Input required autoFocus value={f.name} onChange={set("name")} placeholder="OpenAI" />
        </Field>
        <Field label="Идентификатор" hint={provider ? "Изменить идентификатор нельзя." : "Латинские буквы, цифры, точка, дефис."}>
          <Input required disabled={!!provider} autoCapitalize="none" spellCheck={false} className="font-mono" value={f.id} onChange={set("id")} placeholder="openai" />
        </Field>
      </div>
      <Field label="Адрес API" hint="Адрес API, совместимого с OpenAI, без /chat/completions.">
        <Input required type="url" spellCheck={false} className="font-mono" value={f.base_url} onChange={set("base_url")} placeholder="https://api.openai.com/v1" />
      </Field>
      <Field
        label="Зона"
        hint={
          hasModels
            ? "Зону нельзя сменить, пока у поставщика есть модели: от неё зависят резервные цепочки."
            : "Локальная — модель работает внутри контура, ей можно отправлять чувствительные данные. Внешняя — данные уходят поставщику."
        }
      >
        <Select value={f.zone} disabled={hasModels} onChange={(e) => setF({ ...f, zone: e.target.value as Provider["zone"] })}>
          <option value="external">Внешняя</option>
          <option value="local">Локальная</option>
        </Select>
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          label="Ключ поставщика"
          hint={
            !catalog.secrets
              ? "Сохранение ключа в панели выключено: не задан UZEL_JWT_SECRET. Используйте переменную окружения."
              : provider?.key === "panel"
                ? "Ключ сохранён. Оставьте поле пустым, чтобы не менять его. После смены адреса ключ нужно ввести заново."
                : "Хранится в базе зашифрованным и больше не показывается."
          }
        >
          <Input type="password" autoComplete="off" disabled={!catalog.secrets || f.clear_key} className="font-mono" value={f.api_key} onChange={set("api_key")} placeholder={provider?.key === "panel" ? "••••••••" : "sk-…"} />
        </Field>
        <Field label="Или переменная окружения" hint="Имя переменной окружения шлюза, в которой лежит ключ. Используется, если ключ не сохранён в панели.">
          <Input spellCheck={false} className="font-mono" value={f.api_key_env} onChange={set("api_key_env")} placeholder="OPENAI_API_KEY" />
        </Field>
      </div>
      {provider?.key === "panel" && <CheckBox checked={f.clear_key} onChange={(v) => setF({ ...f, clear_key: v, api_key: "" })} label="Удалить сохранённый ключ" />}
      {provider && <CheckBox checked={f.disabled} onChange={(v) => setF({ ...f, disabled: v })} label="Отключить поставщика" hint="Все его модели перестанут принимать запросы и будут пропускаться в резервных цепочках." />}
      <ErrorNote>{error}</ErrorNote>
      <Actions busy={busy} onDone={onDone} label={provider ? "Сохранить" : "Добавить"} />
    </form>
  );
}

function ModelForm({ catalog, model, save, onDone }: { catalog: Catalog; model?: CatalogModel; save: Save; onDone: () => void }) {
  const [f, setF] = useState({
    id: model?.id ?? "",
    provider: model?.provider ?? catalog.providers[0]?.id ?? "",
    upstream_model: model?.upstream_model ?? "",
    price_in: model?.price_in ? String(model.price_in) : "",
    price_out: model?.price_out ? String(model.price_out) : "",
    disabled: model?.disabled ?? false,
  });
  const [chain, setChain] = useState<string[]>(model?.fallback ?? []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const set = (k: "id" | "upstream_model" | "price_in" | "price_out") => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });

  const zoneOf = (id: string) => catalog.providers.find((p) => p.id === catalog.models.find((m) => m.id === id)?.provider)?.zone;
  const zone = catalog.providers.find((p) => p.id === f.provider)?.zone;
  // Локальная модель не может иметь внешнюю резервную: данные не должны уйти наружу из-за сбоя.
  const allowed = (id: string) => id !== f.id && !(zone === "local" && zoneOf(id) === "external");
  const valid = chain.filter(allowed);
  const candidates = catalog.models.filter((m) => allowed(m.id) && !valid.includes(m.id));
  const move = (i: number, d: number) => {
    const next = [...valid];
    [next[i], next[i + d]] = [next[i + d], next[i]];
    setChain(next);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const next: CatalogModel = {
        id: f.id.trim(),
        provider: f.provider,
        upstream_model: f.upstream_model.trim(),
        price_in: Number(f.price_in.replace(",", ".")) || 0,
        price_out: Number(f.price_out.replace(",", ".")) || 0,
        fallback: valid,
        disabled: f.disabled,
      };
      await save((c) => ({ providers: c.providers, models: model ? c.models.map((m) => (m.id === model.id ? next : m)) : [...c.models, next] }));
      onDone();
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Идентификатор" hint={model ? "Изменить идентификатор нельзя: на него ссылаются ключи и журнал." : "Это имя клиенты указывают в поле model."}>
          <Input required autoFocus={!model} disabled={!!model} autoCapitalize="none" spellCheck={false} className="font-mono" value={f.id} onChange={set("id")} placeholder="gpt-4o-mini" />
        </Field>
        <Field label="Поставщик">
          <Select value={f.provider} onChange={(e) => setF({ ...f, provider: e.target.value })}>
            {catalog.providers.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} · {zoneLabel[p.zone].toLowerCase()}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <Field label="Имя модели у поставщика" hint="Если пусто, поставщику передаётся идентификатор.">
        <Input spellCheck={false} className="font-mono" value={f.upstream_model} onChange={set("upstream_model")} placeholder={f.id || "gpt-4o-mini-2024-07-18"} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Цена входа, ₽ за млн токенов">
          <Input inputMode="decimal" value={f.price_in} onChange={set("price_in")} placeholder="0" />
        </Field>
        <Field label="Цена выхода, ₽ за млн токенов">
          <Input inputMode="decimal" value={f.price_out} onChange={set("price_out")} placeholder="0" />
        </Field>
      </div>

      <div>
        <div className="text-13 font-medium">Резервная цепочка</div>
        <p className="mt-0.5 text-12 text-muted-foreground">
          При сбое шлюз повторяет запрос, затем переходит к моделям цепочки по порядку. {zone === "local" ? "Модель локальная, поэтому в цепочке могут быть только локальные модели." : "Запрос, направленный политикой в локальную зону, внешние модели цепочки пропускает."}
        </p>
        <ol className="mt-2 space-y-1.5">
          {valid.map((id, i) => {
            const m = catalog.models.find((x) => x.id === id);
            const p = catalog.providers.find((x) => x.id === m?.provider);
            return (
              <li key={id} className="flex items-center gap-2 rounded-lg border border-border px-2.5 py-1.5">
                <span className="w-4 shrink-0 text-center text-12 tabular-nums text-muted-foreground">{i + 1}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-13">{id}</span>
                  <span className="block truncate text-12 text-muted-foreground">
                    {p?.name} · {p?.id === f.provider ? "тот же поставщик" : "другой поставщик"}
                  </span>
                </span>
                <Pill tone={p?.zone === "local" ? "green" : "blue"}>{p ? zoneLabel[p.zone] : "—"}</Pill>
                <Button type="button" variant="ghost" size="icon" aria-label={`Поднять ${id}`} disabled={i === 0} onClick={() => move(i, -1)}>
                  <ArrowUp />
                </Button>
                <Button type="button" variant="ghost" size="icon" aria-label={`Опустить ${id}`} disabled={i === valid.length - 1} onClick={() => move(i, 1)}>
                  <ArrowDown />
                </Button>
                <Button type="button" variant="ghost" size="icon" aria-label={`Убрать ${id} из цепочки`} onClick={() => setChain(valid.filter((x) => x !== id))}>
                  <X />
                </Button>
              </li>
            );
          })}
        </ol>
        {candidates.length > 0 ? (
          <Select aria-label="Добавить резервную модель" className="mt-2" value="" onChange={(e) => e.target.value && setChain([...valid, e.target.value])}>
            <option value="">Добавить резервную модель…</option>
            {candidates.map((m) => {
              const p = catalog.providers.find((x) => x.id === m.provider);
              return (
                <option key={m.id} value={m.id}>
                  {m.id} — {p?.name}, {p ? zoneLabel[p.zone].toLowerCase() : ""}
                </option>
              );
            })}
          </Select>
        ) : (
          valid.length === 0 && <p className="mt-2 text-12 text-muted-foreground">Подходящих моделей для цепочки пока нет.</p>
        )}
      </div>

      {model && <CheckBox checked={f.disabled} onChange={(v) => setF({ ...f, disabled: v })} label="Отключить модель" hint="Модель перестанет принимать запросы и будет пропускаться в резервных цепочках." />}
      <ErrorNote>{error}</ErrorNote>
      <Actions busy={busy} onDone={onDone} label={model ? "Сохранить" : "Добавить"} />
    </form>
  );
}

const resilienceFields: { key: keyof Resilience; label: string; hint: string; unit: string }[] = [
  { key: "retries", label: "Повторы", hint: "Сколько раз повторить запрос к той же модели, прежде чем перейти к резервной.", unit: "раз" },
  { key: "backoff_ms", label: "Пауза перед повтором", hint: "Перед каждым следующим повтором пауза удваивается.", unit: "мс" },
  { key: "breaker_failures", label: "Сбоев до отключения модели", hint: "После стольких сбоев подряд шлюз перестаёт отправлять модели запросы.", unit: "сбоев" },
  { key: "breaker_open_s", label: "Пауза до пробного запроса", hint: "Через это время отключённая модель получает один пробный запрос.", unit: "с" },
  { key: "connect_timeout_ms", label: "Предел на соединение", hint: "Сколько ждать установки соединения с моделью.", unit: "мс" },
  { key: "header_timeout_s", label: "Ожидание начала ответа", hint: "Сколько ждать первых байт ответа модели.", unit: "с" },
  { key: "stream_idle_s", label: "Молчание в потоковом ответе", hint: "Если модель молчит дольше посреди ответа, поток обрывается с ошибкой.", unit: "с" },
];

function ResilienceSection({ admin }: { admin: boolean }) {
  const res = useData(api.resilience, []);
  const [draft, setDraft] = useState<Record<string, string>>();
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");

  const current = res.data?.settings;
  useEffect(() => {
    if (current) setDraft(Object.fromEntries(Object.entries(current).map(([k, v]) => [k, String(v)])));
  }, [current]);
  const dirty = !!current && !!draft && resilienceFields.some((f) => String(current[f.key]) !== draft[f.key]);

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const settings = Object.fromEntries(resilienceFields.map((f) => [f.key, Number(draft![f.key])])) as unknown as Resilience;
      res.setData(await api.saveResilience(res.data!.version, settings));
      setSaved(true);
      setTimeout(() => setSaved(false), 2000);
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Section
      title="Поведение при сбоях"
      description="Повторы, отключение сбойной модели и пределы ожидания. Действуют для всех моделей и применяются без перезапуска."
      actions={
        admin && (
          <Button busy={busy} disabled={!dirty} onClick={save}>
            {saved && <Check />}
            {saved ? "Сохранено" : "Сохранить"}
          </Button>
        )
      }
    >
      <ErrorNote>{res.error || error}</ErrorNote>
      {draft && (
        <Card className="divide-y divide-border">
          {resilienceFields.map((f) => (
            <Row key={f.key} label={f.label} hint={f.hint}>
              <Input aria-label={f.label} inputMode="numeric" disabled={!admin} className="w-24 text-right tabular-nums" value={draft[f.key]} onChange={(e) => setDraft({ ...draft, [f.key]: e.target.value.replace(/\D/g, "") })} />
              <span className="w-10 text-13 text-muted-foreground">{f.unit}</span>
            </Row>
          ))}
        </Card>
      )}
    </Section>
  );
}
