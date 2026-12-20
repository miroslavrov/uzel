import { ArrowDown, ArrowRight, ArrowUp, Boxes, Check, MoreHorizontal, Pencil, Plug, Plus, Server, Trash2, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Button, Card, Checkbox, ConfirmDialog, Controller, Dialog, DialogFooter, EmptyState, ErrorNote, Field, HoverCard, Input, Menu, Page, PasswordInput, Pill, Row, Section, Select, SkeletonCards, Stagger, StaggerItem, Switch, Tooltip, rules, toNumber, toast, useKept, useZodForm, z } from "../components/kit";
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
  const keptProvider = useKept(providerForm);
  const keptModel = useKept(modelForm);
  const keptDropProvider = useKept(dropProvider);
  const keptDropModel = useKept(dropModel);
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
        !catalog.error && <SkeletonCards count={4} className="!grid-cols-1 lg:!grid-cols-2" />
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
                <EmptyState icon={<Server />} title="Поставщиков пока нет" hint="Добавьте поставщика, затем подключите его модели." />
              </Card>
            ) : (
              <Stagger className="grid gap-3 lg:grid-cols-2">
                {c.providers.map((p) => {
                  const count = c.models.filter((m) => m.provider === p.id).length;
                  const res = checks[p.id];
                  return (
                    <StaggerItem key={p.id}>
                    <HoverCard className="flex h-full flex-col p-4">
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
                            <Plug /> Проверить связь
                          </Button>
                          <Menu
                            trigger={
                              <Button variant="ghost" size="icon" aria-label={`Действия с поставщиком ${p.name}`} className="ml-auto text-muted-foreground">
                                <MoreHorizontal />
                              </Button>
                            }
                            items={[{ label: "Изменить", icon: <Pencil />, onSelect: () => setProviderForm({ provider: p }) }, { separator: true }, { label: "Удалить", icon: <Trash2 />, danger: true, onSelect: () => setDropProvider(p) }]}
                          />
                        </div>
                      </Can>
                    </HoverCard>
                    </StaggerItem>
                  );
                })}
              </Stagger>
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
                <EmptyState icon={<Boxes />} title="Модели не подключены" hint="Добавьте модель и укажите её поставщика." />
              </Card>
            ) : (
              <Stagger className="grid gap-3 lg:grid-cols-2">
                {c.models.map((m) => {
                  const p = providerOf(m.provider);
                  const off = m.disabled || p?.disabled;
                  const st = states[m.id];
                  return (
                    <StaggerItem key={m.id}>
                    <HoverCard className="flex h-full flex-col p-4">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="min-w-0 flex-1 truncate text-14 font-medium">{m.id}</span>
                        {off && <Pill tone="orange">{m.disabled ? "Отключена" : "Поставщик отключён"}</Pill>}
                        {!off && st === "open" && (
                          <Tooltip content="Модель несколько раз подряд не ответила. Шлюз не отправляет ей запросы и скоро проверит её снова.">
                            <span tabIndex={0} className="cursor-help rounded-md">
                              <Pill tone="red" dot>
                                Не отвечает
                              </Pill>
                            </span>
                          </Tooltip>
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
                        <div className="mt-auto flex flex-wrap gap-2 pt-4">
                          <Button variant="outline" onClick={() => setModelForm({ model: m })}>
                            <Pencil /> Изменить
                          </Button>
                          <Button variant="ghost" className="text-muted-foreground hover:text-destructive" onClick={() => setDropModel(m)}>
                            <Trash2 /> Удалить
                          </Button>
                        </div>
                      </Can>
                    </HoverCard>
                    </StaggerItem>
                  );
                })}
              </Stagger>
            )}
          </Section>

          <ResilienceSection admin={admin} />

          <Dialog open={!!providerForm} onOpenChange={(v) => !v && setProviderForm(null)} title={keptProvider?.provider ? `Поставщик ${keptProvider.provider.name}` : "Новый поставщик"} wide>
            {keptProvider && <ProviderForm catalog={c} provider={keptProvider.provider} save={save} onDone={() => setProviderForm(null)} />}
          </Dialog>
          <Dialog open={!!modelForm} onOpenChange={(v) => !v && setModelForm(null)} title={keptModel?.model ? `Модель ${keptModel.model.id}` : "Новая модель"} wide>
            {keptModel && <ModelForm catalog={c} model={keptModel.model} save={save} onDone={() => setModelForm(null)} />}
          </Dialog>
          <ConfirmDialog
            open={!!dropProvider}
            onOpenChange={(v) => !v && setDropProvider(null)}
            title="Удалить поставщика?"
            body={
              c.models.some((m) => m.provider === keptDropProvider?.id)
                ? `У поставщика «${keptDropProvider?.name}» есть модели. Сначала удалите их или переведите к другому поставщику.`
                : `Поставщик «${keptDropProvider?.name}» и его сохранённый ключ будут удалены.`
            }
            confirm="Удалить"
            typeToConfirm={keptDropProvider?.name}
            onConfirm={async () => {
              await save((c) => ({ providers: c.providers.filter((p) => p.id !== dropProvider!.id), models: c.models }));
              toast.success(`Поставщик «${dropProvider!.name}» удалён`);
            }}
          />
          <ConfirmDialog
            open={!!dropModel}
            onOpenChange={(v) => !v && setDropModel(null)}
            title="Удалить модель?"
            body={`Модель «${keptDropModel?.id}» перестанет принимать запросы сразу и будет убрана из резервных цепочек других моделей.`}
            confirm="Удалить"
            typeToConfirm={keptDropModel?.id}
            onConfirm={async () => {
              await save((c) => ({
                providers: c.providers,
                models: c.models.filter((m) => m.id !== dropModel!.id).map((m) => ({ ...m, fallback: m.fallback?.filter((f) => f !== dropModel!.id) })),
              }));
              toast.success(`Модель ${dropModel!.id} удалена`);
            }}
          />
        </>
      )}
    </Page>
  );
}

type Save = (change: (c: Catalog) => Pick<Catalog, "providers" | "models">) => Promise<void>;

function Actions({ busy, onDone, label }: { busy: boolean; onDone: () => void; label: string }) {
  return (
    <DialogFooter>
      <Button variant="outline" onClick={onDone}>
        Отмена
      </Button>
      <Button type="submit" busy={busy}>
        {label}
      </Button>
    </DialogFooter>
  );
}

const ident = rules.required("Укажите идентификатор").regex(/^[a-zA-Z0-9._:/-]+$/, "Только латинские буквы, цифры, точка, дефис");

const providerSchema = z.object({
  id: ident,
  name: rules.required("Укажите название"),
  zone: z.enum(["external", "local"]),
  base_url: z
    .string()
    .trim()
    .min(1, "Укажите адрес API")
    .refine((s) => /^https?:\/\/[^\s/]+/.test(s), "Адрес должен начинаться с http:// или https://"),
  api_key_env: z.string().trim().regex(/^[A-Za-z_][A-Za-z0-9_]*$|^$/, "Имя переменной: латинские буквы, цифры и подчёркивание"),
  api_key: z.string(),
  clear_key: z.boolean(),
  disabled: z.boolean(),
});

function ProviderForm({ catalog, provider, save, onDone }: { catalog: Catalog; provider?: Provider; save: Save; onDone: () => void }) {
  const form = useZodForm(providerSchema, {
    id: provider?.id ?? "",
    name: provider?.name ?? "",
    zone: provider?.zone ?? "external",
    base_url: provider?.base_url ?? "",
    api_key_env: provider?.api_key_env ?? "",
    api_key: "",
    clear_key: false,
    disabled: provider?.disabled ?? false,
  });
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;
  const clearKey = form.watch("clear_key");
  const hasModels = !!provider && catalog.models.some((m) => m.provider === provider.id);

  const submit = form.handleSubmit(async (v) => {
    setError("");
    if (!provider && catalog.providers.some((p) => p.id === v.id.trim())) {
      form.setError("id", { message: "Поставщик с таким идентификатором уже есть" });
      return;
    }
    try {
      const next = { ...v, id: v.id.trim(), name: v.name.trim(), base_url: v.base_url.trim(), api_key_env: v.api_key_env.trim(), key: provider?.key ?? ("none" as const) };
      await save((c) => ({ providers: provider ? c.providers.map((p) => (p.id === provider.id ? next : p)) : [...c.providers, next], models: c.models }));
      toast.success(provider ? "Поставщик сохранён" : `Поставщик «${next.name}» добавлен`);
      onDone();
    } catch (err) {
      setError(message(err));
    }
  });

  return (
    <form onSubmit={submit} noValidate className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Название" error={errors.name?.message}>
          <Input autoFocus placeholder="OpenAI" invalid={!!errors.name} {...form.register("name")} />
        </Field>
        <Field label="Идентификатор" hint={provider ? "Изменить идентификатор нельзя." : "Латинские буквы, цифры, точка, дефис."} error={errors.id?.message}>
          <Input disabled={!!provider} autoCapitalize="none" spellCheck={false} className="font-mono" placeholder="openai" invalid={!!errors.id} {...form.register("id")} />
        </Field>
      </div>
      <Field label="Адрес API" hint="Адрес API, совместимого с OpenAI, без /chat/completions." error={errors.base_url?.message}>
        <Input inputMode="url" spellCheck={false} className="font-mono" placeholder="https://api.openai.com/v1" invalid={!!errors.base_url} {...form.register("base_url")} />
      </Field>
      <Controller
        control={form.control}
        name="zone"
        render={({ field }) => (
          <Field
            as="div"
            label="Зона"
            hint={
              hasModels
                ? "Зону нельзя сменить, пока у поставщика есть модели: от неё зависят резервные цепочки."
                : "Локальная — модель работает внутри контура, ей можно отправлять чувствительные данные. Внешняя — данные уходят поставщику."
            }
          >
            <Select
              aria-label="Зона"
              value={field.value}
              disabled={hasModels}
              onChange={field.onChange}
              options={[
                { value: "external", label: "Внешняя", dot: "var(--external)" },
                { value: "local", label: "Локальная", dot: "var(--local)" },
              ]}
            />
          </Field>
        )}
      />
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
          <PasswordInput autoComplete="off" disabled={!catalog.secrets || clearKey} className="font-mono" placeholder={provider?.key === "panel" ? "••••••••" : "sk-…"} {...form.register("api_key")} />
        </Field>
        <Field label="Или переменная окружения" hint="Имя переменной окружения шлюза, в которой лежит ключ. Используется, если ключ не сохранён в панели." error={errors.api_key_env?.message}>
          <Input spellCheck={false} className="font-mono" placeholder="OPENAI_API_KEY" invalid={!!errors.api_key_env} {...form.register("api_key_env")} />
        </Field>
      </div>
      {provider?.key === "panel" && (
        <Controller
          control={form.control}
          name="clear_key"
          render={({ field }) => (
            <Checkbox
              checked={field.value}
              onChange={(v) => {
                field.onChange(v);
                if (v) form.setValue("api_key", "");
              }}
              label="Удалить сохранённый ключ"
            />
          )}
        />
      )}
      {provider && <Controller control={form.control} name="disabled" render={({ field }) => <Switch checked={field.value} onChange={field.onChange} label="Отключить поставщика" hint="Все его модели перестанут принимать запросы и будут пропускаться в резервных цепочках." />} />}
      <ErrorNote>{error}</ErrorNote>
      <Actions busy={isSubmitting} onDone={onDone} label={provider ? "Сохранить" : "Добавить"} />
    </form>
  );
}

const modelSchema = z.object({
  id: ident,
  provider: z.string().min(1, "Выберите поставщика"),
  upstream_model: z.string(),
  price_in: rules.amount({ optional: true }),
  price_out: rules.amount({ optional: true }),
  disabled: z.boolean(),
});

function ModelForm({ catalog, model, save, onDone }: { catalog: Catalog; model?: CatalogModel; save: Save; onDone: () => void }) {
  const form = useZodForm(modelSchema, {
    id: model?.id ?? "",
    provider: model?.provider ?? catalog.providers[0]?.id ?? "",
    upstream_model: model?.upstream_model ?? "",
    price_in: model?.price_in ? String(model.price_in) : "",
    price_out: model?.price_out ? String(model.price_out) : "",
    disabled: model?.disabled ?? false,
  });
  const [chain, setChain] = useState<string[]>(model?.fallback ?? []);
  const [error, setError] = useState("");
  const { errors, isSubmitting } = form.formState;
  const f = { id: form.watch("id"), provider: form.watch("provider") };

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

  const submit = form.handleSubmit(async (v) => {
    setError("");
    if (!model && catalog.models.some((m) => m.id === v.id.trim())) {
      form.setError("id", { message: "Модель с таким идентификатором уже есть" });
      return;
    }
    try {
      const next: CatalogModel = {
        id: v.id.trim(),
        provider: v.provider,
        upstream_model: v.upstream_model.trim(),
        price_in: toNumber(v.price_in),
        price_out: toNumber(v.price_out),
        fallback: valid,
        disabled: v.disabled,
      };
      await save((c) => ({ providers: c.providers, models: model ? c.models.map((m) => (m.id === model.id ? next : m)) : [...c.models, next] }));
      toast.success(model ? "Модель сохранена" : `Модель ${next.id} добавлена`);
      onDone();
    } catch (err) {
      setError(message(err));
    }
  });

  return (
    <form onSubmit={submit} noValidate className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Идентификатор" hint={model ? "Изменить идентификатор нельзя: на него ссылаются ключи и журнал." : "Это имя клиенты указывают в поле model."} error={errors.id?.message}>
          <Input autoFocus={!model} disabled={!!model} autoCapitalize="none" spellCheck={false} className="font-mono" placeholder="gpt-4o-mini" invalid={!!errors.id} {...form.register("id")} />
        </Field>
        <Controller
          control={form.control}
          name="provider"
          render={({ field }) => (
            <Field as="div" label="Поставщик" error={errors.provider?.message}>
              <Select
                aria-label="Поставщик"
                value={field.value}
                onChange={field.onChange}
                invalid={!!errors.provider}
                options={catalog.providers.map((p) => ({ value: p.id, label: p.name, hint: zoneLabel[p.zone].toLowerCase(), dot: p.zone === "local" ? "var(--local)" : "var(--external)" }))}
              />
            </Field>
          )}
        />
      </div>
      <Field label="Имя модели у поставщика" hint="Если пусто, поставщику передаётся идентификатор.">
        <Input spellCheck={false} className="font-mono" placeholder={f.id || "gpt-4o-mini-2024-07-18"} {...form.register("upstream_model")} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Цена входа, ₽ за млн токенов" error={errors.price_in?.message}>
          <Input inputMode="decimal" placeholder="0" invalid={!!errors.price_in} {...form.register("price_in")} />
        </Field>
        <Field label="Цена выхода, ₽ за млн токенов" error={errors.price_out?.message}>
          <Input inputMode="decimal" placeholder="0" invalid={!!errors.price_out} {...form.register("price_out")} />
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
                <Button variant="ghost" size="icon" aria-label={`Поднять ${id}`} disabled={i === 0} onClick={() => move(i, -1)}>
                  <ArrowUp />
                </Button>
                <Button variant="ghost" size="icon" aria-label={`Опустить ${id}`} disabled={i === valid.length - 1} onClick={() => move(i, 1)}>
                  <ArrowDown />
                </Button>
                <Button variant="ghost" size="icon" aria-label={`Убрать ${id} из цепочки`} onClick={() => setChain(valid.filter((x) => x !== id))}>
                  <X />
                </Button>
              </li>
            );
          })}
        </ol>
        {candidates.length > 0 ? (
          <Select
            aria-label="Добавить резервную модель"
            className="mt-2"
            value=""
            placeholder="Добавить резервную модель…"
            onChange={(v) => v && setChain([...valid, v])}
            options={candidates.map((m) => {
              const p = catalog.providers.find((x) => x.id === m.provider);
              return { value: m.id, label: m.id, hint: p ? `${p.name}, ${zoneLabel[p.zone].toLowerCase()}` : undefined, dot: p?.zone === "local" ? "var(--local)" : "var(--external)" };
            })}
          />
        ) : (
          valid.length === 0 && <p className="mt-2 text-12 text-muted-foreground">Подходящих моделей для цепочки пока нет.</p>
        )}
      </div>

      {model && <Controller control={form.control} name="disabled" render={({ field }) => <Switch checked={field.value} onChange={field.onChange} label="Отключить модель" hint="Модель перестанет принимать запросы и будет пропускаться в резервных цепочках." />} />}
      <ErrorNote>{error}</ErrorNote>
      <Actions busy={isSubmitting} onDone={onDone} label={model ? "Сохранить" : "Добавить"} />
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
      toast.success("Параметры отказоустойчивости сохранены");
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
