import { BookOpen, KeyRound, MoreHorizontal, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { Button, Card, ConfirmDialog as Confirm, Dialog, EmptyState as Empty, ErrorNote, Field, Input, Page, Pill, Section, Tabs } from "../../components/kit";
import { Loading } from "./ui";
import { cabinet, type Key, type OwnModel } from "../../lib/api";
import { useData } from "../../lib/useData";
import { cn, fmtDate, plural } from "../../lib/utils";
import "./cabinet.css";
import { Code, CopyIcon, Menu, MultiSelect, Select, useAction } from "./ui";

function keyState(k: Key): { label: string; tone: "green" | "red" | "orange" } {
  if (k.revoked_at) return { label: "Отозван", tone: "red" };
  if (k.expires_at && new Date(k.expires_at) < new Date()) return { label: "Просрочен", tone: "orange" };
  if (k.expires_at && new Date(k.expires_at).getTime() - Date.now() < 7 * 864e5) return { label: "Скоро истечёт", tone: "orange" };
  return { label: "Действует", tone: "green" };
}
const alive = (k: Key) => !k.revoked_at && !(k.expires_at && new Date(k.expires_at) < new Date());

const terms = [
  { value: "30", label: "30 дней" },
  { value: "90", label: "90 дней" },
  { value: "180", label: "180 дней" },
  { value: "365", label: "1 год" },
];

export function CabinetKeys() {
  const keys = useData(cabinet.keys, []);
  const models = useData(cabinet.models, []);
  const [creating, setCreating] = useState(false);
  const [secret, setSecret] = useState<{ name: string; value: string; models: string[] } | null>(null);
  const [revoking, setRevoking] = useState<Key | null>(null);
  const [reissuing, setReissuing] = useState<Key | null>(null);
  const [guide, setGuide] = useState<Key | null>(null);
  const [showOld, setShowOld] = useState(false);

  const active = keys.data?.filter(alive) ?? [];
  const old = keys.data?.filter((k) => !alive(k)) ?? [];
  const allowed = models.data?.models.filter((m) => m.allowed) ?? [];
  const full = !!models.data && active.length >= models.data.max_keys;

  return (
    <Page
      wide
      title="Мои ключи"
      description="Ключ указывается в инструменте вместо ключа поставщика модели. Шлюз хранит только хеш ключа: целиком он показывается один раз, при выпуске."
      actions={
        <Button onClick={() => setCreating(true)} disabled={!models.data}>
          <Plus /> Выпустить ключ
        </Button>
      }
    >
      <ErrorNote>{keys.error || models.error}</ErrorNote>
      <Card className="overflow-hidden">
        {!keys.data ? (
          !keys.error && <Loading />
        ) : active.length === 0 ? (
          <Empty icon={<KeyRound />} title="Действующих ключей нет" hint="Выпустите ключ и укажите его в своём инструменте вместе с адресом шлюза." action={<Button onClick={() => setCreating(true)}>Выпустить ключ</Button>} />
        ) : (
          <div className="divide-y divide-border">
            {active.map((k) => (
              <KeyRow key={k.id} k={k} onGuide={() => setGuide(k)} onReissue={() => setReissuing(k)} onRevoke={() => setRevoking(k)} />
            ))}
          </div>
        )}
      </Card>

      {old.length > 0 && (
        <Section
          title="Отозванные и просроченные"
          actions={
            <Button variant="ghost" onClick={() => setShowOld(!showOld)}>
              {showOld ? "Скрыть" : `Показать ${old.length}`}
            </Button>
          }
        >
          {showOld && (
            <Card className="divide-y divide-border overflow-hidden">
              {old.map((k) => (
                <KeyRow key={k.id} k={k} />
              ))}
            </Card>
          )}
        </Section>
      )}

      <Section title="Как подключить инструмент" description="Адрес шлюза и ключ подставляются в настройки инструмента. Ключ в примерах замените своим.">
        <Card className="p-4">
          <Guide secret="" models={allowed.map((m) => m.id)} />
        </Card>
      </Section>

      <Dialog open={creating} onOpenChange={setCreating} title="Новый ключ" description={full ? undefined : "Ключ действует в пределах того, что вам разрешено."}>
        {creating &&
          (full ? (
            <LimitReached max={models.data!.max_keys} />
          ) : allowed.length === 0 ? (
            <NoModels />
          ) : (
            <IssueForm
              models={allowed}
              maxRPM={models.data?.max_rpm ?? 0}
              onCancel={() => setCreating(false)}
              onDone={(k, value) => {
                setCreating(false);
                setSecret({ name: k.name, value, models: k.models });
                keys.reload();
              }}
            />
          ))}
      </Dialog>

      <Dialog wide open={!!secret} onOpenChange={(v) => !v && setSecret(null)} title="Ключ выпущен" description={`Скопируйте ключ «${secret?.name ?? ""}» сейчас: повторно шлюз его не покажет.`}>
        {secret && (
          <div className="space-y-5">
            <div className="flex items-center gap-2 rounded-lg border border-border bg-wash py-1.5 pl-3 pr-1.5">
              <span className="min-w-0 flex-1 break-all font-mono text-12">{secret.value}</span>
              <CopyIcon text={secret.value} label="Скопировать ключ" />
            </div>
            <Guide secret={secret.value} models={secret.models} />
            <div className="flex justify-end">
              <Button onClick={() => setSecret(null)}>Готово</Button>
            </div>
          </div>
        )}
      </Dialog>

      <Dialog wide open={!!guide} onOpenChange={(v) => !v && setGuide(null)} title={`Подключение ключа «${guide?.name ?? ""}»`} description="Сам ключ шлюз не хранит: подставьте значение, сохранённое при выпуске.">
        {guide && <Guide secret="" models={guide.models} />}
      </Dialog>

      <Confirm
        open={!!revoking}
        onOpenChange={(v) => !v && setRevoking(null)}
        title="Отозвать ключ?"
        body={`Ключ «${revoking?.name ?? ""}» перестанет действовать сразу. Отменить отзыв нельзя.`}
        confirm="Отозвать"
        onConfirm={async () => {
          await cabinet.revokeKey(revoking!.id);
          await keys.reload();
        }}
      />
      <Confirm
        open={!!reissuing}
        onOpenChange={(v) => !v && setReissuing(null)}
        title="Перевыпустить ключ?"
        body={`Будет выпущен новый ключ с теми же настройками, а прежний ключ «${reissuing?.name ?? ""}» сразу перестанет действовать. Новый ключ нужно будет указать в инструментах.`}
        confirm="Перевыпустить"
        onConfirm={async () => {
          const r = await cabinet.reissueKey(reissuing!.id);
          setSecret({ name: r.key.name, value: r.secret, models: r.key.models });
          await keys.reload();
        }}
      />
    </Page>
  );
}

function KeyRow({ k, onGuide, onReissue, onRevoke }: { k: Key; onGuide?: () => void; onReissue?: () => void; onRevoke?: () => void }) {
  const st = keyState(k);
  const live = alive(k);
  return (
    <div className="flex items-start gap-3 px-4 py-3.5 transition-colors hover:bg-accent/40">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className={cn("truncate text-14 font-medium", !live && "text-muted-foreground")}>{k.name}</span>
          <Pill tone={st.tone}>{st.label}</Pill>
        </div>
        <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-12 text-muted-foreground">
          <span className="font-mono">{k.prefix}…</span>
          <span>выпущен {fmtDate(k.created_at)}</span>
          {k.expires_at && <span>действует до {fmtDate(k.expires_at)}</span>}
          {k.revoked_at && <span>отозван {fmtDate(k.revoked_at)}</span>}
        </div>
        <div className="mt-2 flex flex-wrap gap-1">
          {k.models?.length ? k.models.map((m) => <Pill key={m}>{m}</Pill>) : <Pill>все разрешённые модели</Pill>}
          <Pill>{k.rpm ? `${k.rpm} ${plural(k.rpm, "запрос", "запроса", "запросов")} в минуту` : "без предела частоты"}</Pill>
        </div>
      </div>
      {live && (
        <Menu
          trigger={
            <Button variant="ghost" size="icon" aria-label={`Действия с ключом ${k.name}`} className="text-muted-foreground">
              <MoreHorizontal />
            </Button>
          }
          items={[{ label: "Как подключить", icon: <BookOpen />, onSelect: onGuide! }, { label: "Перевыпустить", icon: <RefreshCw />, onSelect: onReissue! }, "separator", { label: "Отозвать", icon: <Trash2 />, onSelect: onRevoke!, danger: true }]}
        />
      )}
    </div>
  );
}

function LimitReached({ max }: { max: number }) {
  return (
    <div className="space-y-4 text-13 text-muted-foreground">
      <p>
        Самостоятельно можно держать не больше {max} {plural(max, "действующего ключа", "действующих ключей", "действующих ключей")}. Отзовите ненужный ключ или попросите ещё один заявкой — её рассмотрит руководитель.
      </p>
      <div className="flex justify-end">
        <Link to="/cabinet/claims?new=key">
          <Button>Подать заявку</Button>
        </Link>
      </div>
    </div>
  );
}

function NoModels() {
  return (
    <div className="space-y-4 text-13 text-muted-foreground">
      <p>Вам пока не разрешена ни одна модель. Попросите доступ к модели заявкой — после одобрения ключ можно будет выпустить.</p>
      <div className="flex justify-end">
        <Link to="/cabinet/claims?new=model">
          <Button>Подать заявку</Button>
        </Link>
      </div>
    </div>
  );
}

function IssueForm({ models, maxRPM, onCancel, onDone }: { models: OwnModel[]; maxRPM: number; onCancel: () => void; onDone: (k: Key, secret: string) => void }) {
  const [name, setName] = useState("");
  const [chosen, setChosen] = useState<string[]>(models.map((m) => m.id));
  const [rpm, setRpm] = useState(maxRPM ? String(maxRPM) : "");
  const [days, setDays] = useState("90");
  const act = useAction();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    act.run(async () => {
      const r = await cabinet.issueKey({ name: name.trim(), models: chosen, rpm: Number(rpm) || 0, days: Number(days) });
      onDone(r.key, r.secret);
    });
  };
  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label="Название" hint="Например, по инструменту: «Cursor на рабочем ноутбуке».">
        <Input autoFocus required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Модели" hint="Ключ откроет только выбранные модели из разрешённых вам.">
        <MultiSelect
          label="Модели"
          value={chosen}
          onChange={setChosen}
          placeholder="Выберите модели"
          options={models.map((m) => ({ value: m.id, label: m.id, hint: m.zone === "local" ? "локальная зона" : "внешняя зона" }))}
        />
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label="Запросов в минуту" hint={maxRPM ? `Не больше ${maxRPM}.` : "Пусто — без предела."}>
          <Input inputMode="numeric" value={rpm} onChange={(e) => setRpm(e.target.value.replace(/\D/g, ""))} placeholder={maxRPM ? String(maxRPM) : "без предела"} />
        </Field>
        <Field label="Срок действия">
          <Select label="Срок действия" value={days} onChange={setDays} options={terms} />
        </Field>
      </div>
      <ErrorNote>{act.error}</ErrorNote>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onCancel}>
          Отмена
        </Button>
        <Button type="submit" busy={act.busy} disabled={!name.trim() || chosen.length === 0}>
          Выпустить
        </Button>
      </div>
    </form>
  );
}

type Tool = "cursor" | "claude" | "sdk" | "curl";
const tools: { value: Tool; label: string }[] = [
  { value: "cursor", label: "Cursor" },
  { value: "claude", label: "Claude Code" },
  { value: "sdk", label: "OpenAI SDK" },
  { value: "curl", label: "curl" },
];

// Guide — пошаговая инструкция подключения. Ключ подставляется, только пока
// открыто окно выпуска: больше он нигде не хранится.
function Guide({ secret, models }: { secret: string; models: string[] }) {
  const [tool, setTool] = useState<Tool>("cursor");
  const base = location.origin;
  const key = secret || "<ваш ключ>";
  const model = models[0] ?? "<модель>";
  const steps: Record<Tool, { text: string; code?: string }[]> = {
    cursor: [
      { text: "Откройте Cursor Settings → Models и включите «Override OpenAI Base URL». Укажите адрес шлюза:", code: `${base}/v1` },
      { text: "В поле «OpenAI API Key» вставьте ключ:", code: key },
      { text: "Нажмите «Add model» и добавьте название модели в точности как в шлюзе:", code: model },
      { text: "Нажмите «Verify». Cursor отправит пробный запрос — он появится в разделе «Мои запросы»." },
    ],
    claude: [
      { text: "Задайте адрес шлюза и ключ в переменных окружения (добавьте в ~/.bashrc или ~/.zshrc):", code: `export ANTHROPIC_BASE_URL=${base}\nexport ANTHROPIC_AUTH_TOKEN=${key}\nexport ANTHROPIC_MODEL=${model}` },
      { text: "Запустите Claude Code в каталоге проекта:", code: "claude" },
      { text: "Проверьте подключение командой /status: в строке адреса должен быть шлюз." },
    ],
    sdk: [
      { text: "Установите библиотеку:", code: "npm install openai" },
      { text: "Укажите адрес шлюза и ключ при создании клиента:", code: `import OpenAI from "openai";\n\nconst client = new OpenAI({\n  baseURL: "${base}/v1",\n  apiKey: process.env.UZEL_KEY, // ${key}\n});\n\nconst reply = await client.chat.completions.create({\n  model: "${model}",\n  messages: [{ role: "user", content: "Привет" }],\n});\nconsole.log(reply.choices[0].message.content);` },
      { text: "Ключ держите в переменной окружения, а не в коде: шлюз проверяет запросы на секреты и поступит с таким запросом по политике." },
    ],
    curl: [
      { text: "Отправьте запрос из терминала:", code: `curl ${base}/v1/chat/completions \\\n  -H "Authorization: Bearer ${key}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model": "${model}", "messages": [{"role": "user", "content": "Привет"}]}'` },
      { text: "Заголовки ответа X-Uzel-Decision и X-Uzel-Cache показывают решение шлюза и попадание в кэш." },
    ],
  };
  return (
    <div>
      <Tabs value={tool} onChange={setTool} items={tools} />
      <ol key={tool} className="stagger mt-4 space-y-4">
        {steps[tool].map((s, i) => (
          <li key={i} className="flex gap-3">
            <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-accent text-12 font-medium tabular-nums">{i + 1}</span>
            <div className="min-w-0 flex-1 space-y-2 pt-0.5">
              <p className="text-13">{s.text}</p>
              {s.code && <Code>{s.code}</Code>}
            </div>
          </li>
        ))}
      </ol>
    </div>
  );
}
