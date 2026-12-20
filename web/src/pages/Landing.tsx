import { ArrowRight, Ban, BarChart3, Check, Cloud, Code2, EyeOff, FlaskConical, Gauge, KeyRound, Minus, Moon, Network, ScrollText, Server, ShieldCheck, Sun, Terminal, Users, Workflow, X } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { AnimatePresence, CopyButton, Counter, Reveal, Tabs, Tooltip, motion, useReducedMotion } from "../components/kit";
import { cn } from "../lib/utils";

const repo = "https://github.com/miroslavrov/uzel";

function toggleTheme() {
  const dark = !document.documentElement.classList.contains("dark");
  document.documentElement.classList.toggle("dark", dark);
  localStorage.setItem("uzel-theme", dark ? "dark" : "light");
  return dark;
}

function Logo() {
  return (
    <span className="flex items-center gap-2 text-15 font-semibold text-strong">
      <span className="flex size-6 items-center justify-center rounded-md bg-brand text-white">
        <Network className="size-3.5" />
      </span>
      Узел
    </span>
  );
}

const linkPrimary =
  "inline-flex h-10 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-14 font-medium text-primary-foreground transition-[opacity,transform] hover:opacity-90 active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";
const linkOutline =
  "inline-flex h-10 items-center justify-center gap-2 rounded-lg border border-border bg-card px-4 text-14 font-medium transition-[background-color,transform] hover:bg-accent active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";
const h2 = "text-balance text-[1.5rem] font-semibold tracking-tight text-strong sm:text-[1.875rem]";
const wrap = "mx-auto max-w-6xl px-4 sm:px-6";

type Route = "external" | "mask" | "local" | "block";

const routes: Record<Route, { name: string; icon: typeof Cloud; color: string; when: string }> = {
  external: { name: "Внешняя модель", icon: Cloud, color: "var(--external)", when: "В запросе нет чувствительных данных" },
  mask: { name: "Внешняя модель с маской", icon: EyeOff, color: "var(--mask)", when: "Найдены персональные данные" },
  local: { name: "Локальная модель", icon: Server, color: "var(--local)", when: "Внутренний документ или кодовое название" },
  block: { name: "Отказ", icon: Ban, color: "var(--block)", when: "Ключ доступа, пароль, закрытый ключ" },
};

// Примеры для схемы составлены из ненастоящих значений.
const examples: { route: Route; tool: string; text: ReactNode; found: string; out: string }[] = [
  { route: "external", tool: "Cursor", text: "Напиши функцию сортировки слиянием на Go", found: "Ничего не найдено", out: "Запрос ушёл без изменений" },
  {
    route: "mask",
    tool: "Скрипт",
    text: (
      <>
        Составь письмо клиенту, ИНН <mark className="rounded bg-[color-mix(in_srgb,var(--mask)_22%,transparent)] px-0.5 text-foreground">500100732259</mark>
      </>
    ),
    found: "Персональные данные: ИНН",
    out: "Модель видит [[ИНН_1]], в ответе значение возвращается",
  },
  {
    route: "local",
    tool: "Claude Code",
    text: (
      <>
        Что нового по проекту <mark className="rounded bg-[color-mix(in_srgb,var(--local)_22%,transparent)] px-0.5 text-foreground">Гранит</mark>?
      </>
    ),
    found: "Внутренние сведения: кодовое название",
    out: "Запрос не покинул контур",
  },
  {
    route: "block",
    tool: "Агент",
    text: (
      <>
        Почему не работает? KEY=<mark className="rounded bg-[color-mix(in_srgb,var(--block)_22%,transparent)] px-0.5 text-foreground">AKIAIOSFODNN7EXAMPLE</mark>
      </>
    ),
    found: "Секреты: ключ доступа AWS",
    out: "Запрос никуда не отправлен",
  },
];

const stages = ["Ключ, лимиты и бюджет", "Поиск чувствительных данных", "Решение по политике"];

function Wire({ color, active, vertical }: { color: string; active: boolean; vertical?: boolean }) {
  return (
    <svg aria-hidden className={vertical ? "mx-auto h-8 w-2 lg:hidden" : "hidden h-2 w-full min-w-8 lg:block"} preserveAspectRatio="none" viewBox={vertical ? "0 0 2 32" : "0 0 64 2"}>
      <line x1={vertical ? 1 : 0} y1={vertical ? 0 : 1} x2={vertical ? 1 : 64} y2={vertical ? 32 : 1} stroke="var(--border)" strokeWidth="2" vectorEffect="non-scaling-stroke" />
      {active && <line className="kit-flow" x1={vertical ? 1 : 0} y1={vertical ? 0 : 1} x2={vertical ? 1 : 64} y2={vertical ? 32 : 1} stroke={color} strokeWidth="2" strokeLinecap="round" vectorEffect="non-scaling-stroke" />}
    </svg>
  );
}

// Flow — схема пути запроса: пример слева проходит стадии шлюза и попадает в одно из четырёх направлений.
function Flow() {
  const reduce = useReducedMotion();
  const [i, setI] = useState(0);
  const [stage, setStage] = useState(0);
  const [auto, setAuto] = useState(true);
  const ex = examples[i];
  const r = routes[ex.route];
  const done = stage >= stages.length;

  // Стадии загораются по очереди; после решения схема показывает следующий пример.
  useEffect(() => {
    if (reduce) {
      setStage(stages.length);
      return;
    }
    if (!done) {
      const t = setTimeout(() => setStage((s) => s + 1), 650);
      return () => clearTimeout(t);
    }
    if (!auto) return;
    const t = setTimeout(() => {
      setI((v) => (v + 1) % examples.length);
      setStage(0);
    }, 2600);
    return () => clearTimeout(t);
  }, [stage, done, auto, reduce, i]);

  const pick = (n: number) => {
    setAuto(false);
    setI(n);
    setStage(0);
  };

  return (
    <div className="rounded-2xl border border-border bg-card p-4 shadow-l3 sm:p-6" onMouseEnter={() => setAuto(false)}>
      <div role="tablist" aria-label="Пример запроса" className="mb-5 flex flex-wrap gap-1.5">
        {examples.map((e, n) => (
          <button
            key={e.route}
            role="tab"
            type="button"
            aria-selected={n === i}
            onClick={() => pick(n)}
            className={cn("relative flex h-8 items-center gap-2 rounded-full px-3 text-13 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring", n === i ? "text-foreground" : "text-muted-foreground hover:text-foreground")}
          >
            {n === i && <motion.span layoutId="flow-tab" className="absolute inset-0 rounded-full bg-accent" transition={{ type: "spring", stiffness: 500, damping: 40 }} />}
            <span className="relative size-2 rounded-full" style={{ background: routes[e.route].color }} />
            <span className="relative">{routes[e.route].name}</span>
          </button>
        ))}
      </div>

      <div className="grid items-center lg:grid-cols-[minmax(0,1fr)_56px_minmax(0,1fr)_56px_minmax(0,1.1fr)]">
        <div className="rounded-xl border border-border bg-wash p-4">
          <div className="flex items-center gap-2 text-12 text-muted-foreground">
            <Terminal className="size-3.5" /> Инструмент разработчика
          </div>
          <AnimatePresence mode="wait">
            <motion.div key={i} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -6 }} transition={{ duration: 0.2 }}>
              <div className="mt-2 text-13 font-medium">{ex.tool}</div>
              <p className="mt-1.5 min-h-[3.75rem] break-words rounded-lg border border-border bg-card p-2.5 font-mono text-12 leading-relaxed">{ex.text}</p>
            </motion.div>
          </AnimatePresence>
        </div>

        <div>
          <Wire color="var(--brand)" active={!done} />
          <Wire vertical color="var(--brand)" active={!done} />
        </div>

        <div className="rounded-xl border border-brand/40 bg-brand-tint p-4">
          <div className="flex items-center gap-2 text-13 font-semibold">
            <span className="flex size-6 items-center justify-center rounded-md bg-brand text-white">
              <Network className="size-3.5" />
            </span>
            Узел
            <span className="ml-auto text-11 font-normal text-muted-foreground">внутри контура</span>
          </div>
          <ol className="mt-3 space-y-1.5">
            {stages.map((s, n) => (
              <li key={s} className={cn("flex items-center gap-2 rounded-lg px-2 py-1.5 text-13 transition-colors duration-300", stage > n ? "bg-card text-foreground shadow-l1" : "text-muted-foreground")}>
                <span className={cn("flex size-4 shrink-0 items-center justify-center rounded-full border transition-colors duration-300", stage > n ? "border-brand bg-brand text-white" : "border-border")}>{stage > n && <Check className="size-2.5" strokeWidth={3} />}</span>
                {s}
              </li>
            ))}
          </ol>
          <div className="mt-2 min-h-5 px-2 text-12 text-muted-foreground" aria-live="polite">
            {stage >= 2 && ex.found}
          </div>
        </div>

        <div>
          <Wire color={r.color} active={done} />
          <Wire vertical color={r.color} active={done} />
        </div>

        <ul className="space-y-1.5">
          {(Object.keys(routes) as Route[]).map((k) => {
            const x = routes[k];
            const on = done && k === ex.route;
            return (
              <motion.li key={k} animate={{ scale: on ? 1.02 : 1, opacity: done && !on ? 0.5 : 1 }} transition={{ duration: 0.25 }} className="rounded-xl border bg-card px-3 py-2.5" style={{ borderColor: on ? x.color : "var(--border)", boxShadow: on ? `0 0 0 3px color-mix(in srgb, ${x.color} 16%, transparent)` : undefined }}>
                <div className="flex items-center gap-2.5">
                  <span className="flex size-7 shrink-0 items-center justify-center rounded-lg" style={{ background: `color-mix(in srgb, ${x.color} 14%, transparent)`, color: x.color }}>
                    <x.icon className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="text-13 font-medium">{x.name}</div>
                    <div className="text-12 text-muted-foreground">{on ? ex.out : x.when}</div>
                  </div>
                </div>
              </motion.li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

const facts = [
  { value: 100, format: (v: number) => `${Math.round(v)} %`, label: "чувствительных запросов найдено на типовом наборе из 1050" },
  { value: 0.8, format: (v: number) => `${v.toFixed(1).replace(".", ",")} мс`, label: "добавляет шлюз к запросу в 10 КБ" },
  { value: 0, format: (v: number) => String(Math.round(v)), label: "значений ушло наружу при маскировании на 350 запросах" },
];

const features: { icon: ReactNode; title: string; body: string }[] = [
  { icon: <ShieldCheck />, title: "Проверка до отправки", body: "Правила с проверкой контрольных сумм находят ключи, токены, банковские карты, ИНН, СНИЛС и паспорта. Локальная модель оценивает тексты, в которых правила ничего не нашли." },
  { icon: <EyeOff />, title: "Обратимое маскирование", body: "Чувствительное значение заменяется меткой, а в ответе модели возвращается на место, в том числе в потоковом ответе." },
  { icon: <KeyRound />, title: "Виртуальные ключи", body: "Сотрудники и агенты получают ключи шлюза, а не ключи поставщиков. У ключа свой список моделей, предел запросов и срок действия." },
  { icon: <Gauge />, title: "Лимиты и бюджеты", body: "Предел запросов в минуту и бюджет в рублях на ключ, команду или всю организацию. Исчерпанный бюджет закрывает только внешние модели." },
  { icon: <Workflow />, title: "Резервные цепочки", body: "При сбое модели запрос уходит следующей в цепочке, в том числе модели другого поставщика. Из локальной зоны во внешнюю цепочка не ведёт никогда." },
  { icon: <ScrollText />, title: "Журнал без содержимого", body: "В журнале записано, кто, когда, в какую модель и с каким решением обратился. Тексты запросов и ответов не сохраняются." },
  { icon: <FlaskConical />, title: "Проверка запроса в панели", body: "Вставьте текст и увидите, что найдёт шлюз, какое правило сработает и куда запрос пойдёт. Текст при этом никуда не отправляется и не сохраняется." },
  { icon: <Users />, title: "Роли и перечень действий", body: "Четыре роли с разными правами. Каждое изменение настроек и каждая отклонённая попытка записываются с именем пользователя." },
  { icon: <BarChart3 />, title: "Обзор расходов и решений", body: "Запросы, токены и расходы по дням, моделям, командам и ключам. Видно, сколько запросов ушло наружу, а сколько осталось в контуре." },
];

type Mark = "yes" | "part" | "no";
const products = ["Узел", "LiteLLM", "Portkey", "Kong AI Gateway", "Helicone"];
const comparison: { name: string; hint: string; marks: Mark[] }[] = [
  { name: "Единый адрес для разных моделей", hint: "Инструмент меняет только адрес и ключ.", marks: ["yes", "yes", "yes", "yes", "yes"] },
  { name: "Виртуальные ключи, лимиты и бюджеты", hint: "Ключи поставщиков не раздаются сотрудникам.", marks: ["yes", "yes", "yes", "part", "part"] },
  { name: "Локальная и внешняя зоны как основа конструкции", hint: "Зона — свойство поставщика; резервная цепочка не может вывести запрос из локальной зоны.", marks: ["yes", "no", "no", "no", "no"] },
  { name: "Маршрут по классу найденных данных", hint: "Секрет — отказ, персональные данные — маска, внутренние сведения — локальная модель.", marks: ["yes", "part", "part", "part", "no"] },
  { name: "Сбой проверки не открывает путь наружу", hint: "Если проверка не сработала, запрос остаётся в контуре или отклоняется.", marks: ["yes", "no", "no", "no", "no"] },
  { name: "Содержимое запросов не хранится вообще", hint: "Ни в журнале, ни в показателях. У остальных хранение содержимого — основа наблюдаемости и отключается настройкой.", marks: ["yes", "part", "part", "part", "part"] },
  { name: "Словарь организации на русском материале", hint: "ИНН, СНИЛС, паспорт, счета, кодовые названия, внутренние домены и подсети.", marks: ["yes", "no", "no", "no", "no"] },
  { name: "Глубокая аналитика и трассировка сеансов", hint: "Здесь аналоги сильнее: десятки показателей, сеансы агента, поиск причины скачка расходов.", marks: ["part", "part", "yes", "part", "yes"] },
];
const markView: Record<Mark, { icon: typeof Check; label: string; className: string }> = {
  yes: { icon: Check, label: "есть", className: "bg-[color-mix(in_srgb,var(--success)_14%,transparent)] text-success" },
  part: { icon: Minus, label: "частично или настройкой", className: "bg-accent text-muted-foreground" },
  no: { icon: X, label: "нет", className: "text-muted-foreground/50" },
};

const roles: { value: string; label: string; lead: string; points: string[] }[] = [
  { value: "dev", label: "Разработчик", lead: "Работает как раньше: в IDE, агенте или скрипте меняются только адрес и ключ.", points: ["Запросы в формате OpenAI и Anthropic, потоковые ответы", "Понятная ошибка с названием правила, если запрос отклонён", "Локальная модель отвечает, даже когда бюджет на внешние исчерпан"] },
  { value: "security", label: "Офицер безопасности", lead: "Задаёт, какие данные куда можно отправлять, и видит, что правила соблюдаются.", points: ["Политика по классам данных и словарь организации с историей версий", "Проверка любого текста в панели до того, как правило начнёт действовать", "Отзыв любого ключа и перечень действий в панели"] },
  { value: "lead", label: "Руководитель команды", lead: "Видит расходы и запросы своей команды и сам управляет её доступом.", points: ["Выпуск и отзыв ключей своей команды", "Бюджеты на ключи команды", "Журнал и расходы только по своей команде"] },
  { value: "admin", label: "Администратор", lead: "Подключает модели и поставщиков и отвечает за работу шлюза.", points: ["Поставщики, модели и резервные цепочки без перезапуска", "Параметры повторов и отключения сбойных моделей", "Учётные записи и роли сотрудников"] },
  { value: "viewer", label: "Наблюдатель", lead: "Смотрит, но ничего не меняет: подходит аудитору или руководителю.", points: ["Обзор расходов и решений", "Журнал запросов без их содержимого", "Действующие настройки только для чтения"] },
];

const snippets: { value: string; label: string; icon: ReactNode; note: string; code: string }[] = [
  {
    value: "curl",
    label: "curl",
    icon: <Terminal className="size-3.5" />,
    note: "Запрос в формате OpenAI. Ключ выпускается в панели, в разделе «Ключи».",
    code: `curl http://localhost:8080/v1/chat/completions \\
  -H "Authorization: Bearer $UZEL_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-4o-mini",
    "messages": [{"role": "user", "content": "Привет!"}]
  }'`,
  },
  {
    value: "sdk",
    label: "OpenAI SDK",
    icon: <Code2 className="size-3.5" />,
    note: "В существующем коде меняются две строки: адрес и ключ.",
    code: `import OpenAI from "openai";

const client = new OpenAI({
  baseURL: "http://localhost:8080/v1", // адрес шлюза
  apiKey: process.env.UZEL_KEY,        // ключ шлюза, не поставщика
});

const answer = await client.chat.completions.create({
  model: "gpt-4o-mini",
  messages: [{ role: "user", content: "Привет!" }],
});`,
  },
  {
    value: "claude",
    label: "Claude Code",
    icon: <Terminal className="size-3.5" />,
    note: "Шлюз принимает и формат Anthropic (/v1/messages), поэтому агенту достаточно двух переменных.",
    code: `export ANTHROPIC_BASE_URL=http://localhost:8080
export ANTHROPIC_API_KEY=uz_...

claude`,
  },
];

const steps = [
  { title: "Запустите шлюз", body: "Одна команда поднимает шлюз, базу, панель и две учебные модели.", code: "docker compose up --build" },
  { title: "Выпустите ключ", body: "В панели: раздел «Ключи», кнопка «Выпустить ключ». Ключ показывается один раз.", code: "uz_4f1c…" },
  { title: "Смените адрес в инструменте", body: "IDE, агент или скрипт работают как раньше: шлюз принимает запросы в формате OpenAI и Anthropic.", code: "OPENAI_BASE_URL=http://localhost:8080/v1" },
];

function Connect() {
  const [tab, setTab] = useState("curl");
  return (
    <Tabs
      value={tab}
      onChange={setTab}
      items={snippets.map((s) => ({
        value: s.value,
        label: s.label,
        icon: s.icon,
        content: (
          <div className="overflow-hidden rounded-xl border border-border bg-card shadow-l1">
            <div className="flex items-center gap-2 border-b border-border px-3 py-2">
              <span className="flex gap-1.5" aria-hidden>
                <i className="size-2.5 rounded-full bg-border" />
                <i className="size-2.5 rounded-full bg-border" />
                <i className="size-2.5 rounded-full bg-border" />
              </span>
              <span className="ml-auto" />
              <CopyButton text={s.code} variant="ghost" size="sm" />
            </div>
            <pre className="overflow-x-auto p-4 font-mono text-12 leading-relaxed sm:text-13">
              <code>{s.code}</code>
            </pre>
            <p className="border-t border-border bg-wash px-4 py-2.5 text-13 text-muted-foreground">{s.note}</p>
          </div>
        ),
      }))}
    />
  );
}

export function Landing() {
  const [dark, setDark] = useState(() => document.documentElement.classList.contains("dark"));
  const [role, setRole] = useState("dev");
  return (
    <div className="min-h-full bg-background text-foreground">
      <header className="sticky top-0 z-20 border-b border-border bg-background/85 backdrop-blur">
        <div className={cn(wrap, "flex h-14 items-center gap-2")}>
          <Logo />
          <nav className="ml-6 hidden items-center gap-5 text-13 text-muted-foreground md:flex" aria-label="Разделы страницы">
            {[
              ["#how", "Как работает"],
              ["#features", "Возможности"],
              ["#compare", "Сравнение"],
              ["#roles", "Кому"],
              ["#connect", "Подключение"],
            ].map(([href, label]) => (
              <a key={href} className="transition-colors hover:text-foreground" href={href}>
                {label}
              </a>
            ))}
          </nav>
          <div className="ml-auto flex items-center gap-2">
            <Tooltip content={dark ? "Светлая тема" : "Тёмная тема"} side="bottom">
              <button
                type="button"
                aria-label={dark ? "Включить светлую тему" : "Включить тёмную тему"}
                onClick={() => setDark(toggleTheme())}
                className="flex size-9 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-accent hover:text-foreground [&_svg]:size-4"
              >
                {dark ? <Sun /> : <Moon />}
              </button>
            </Tooltip>
            <a className={linkPrimary + " !h-9"} href="/app">
              Войти
            </a>
          </div>
        </div>
      </header>

      <main>
        <section className="relative overflow-hidden">
          <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-[520px] [background:radial-gradient(700px_circle_at_50%_-20%,var(--brand-tint),transparent_70%)]" />
          <div className={cn(wrap, "relative pb-14 pt-12 sm:pb-20 sm:pt-20")}>
            <motion.div initial={{ opacity: 0, y: 16 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.5, ease: [0.23, 1, 0.32, 1] }} className="mx-auto max-w-3xl text-center">
              <p className="inline-flex items-center gap-2 rounded-full border border-border bg-card px-3 py-1 text-12 font-medium text-muted-foreground shadow-l1">
                <span className="size-1.5 rounded-full bg-brand" /> Шлюз к языковым моделям для разработки
              </p>
              <h1 className="mt-5 text-balance text-[2rem] font-semibold leading-[1.08] tracking-tight text-strong sm:text-[3.5rem]">Языковые модели в разработке — без утечки кода и данных</h1>
              <p className="mx-auto mt-5 max-w-2xl text-pretty text-[1.0625rem] leading-relaxed text-muted-foreground">
                Узел стоит между инструментами разработчика и моделями. Каждый запрос он проверяет до отправки и решает: пропустить во внешнюю модель, замаскировать данные, оставить в локальной модели или отклонить.
              </p>
              <div className="mt-8 flex flex-col justify-center gap-3 sm:flex-row">
                <a className={linkPrimary} href="/app">
                  Открыть панель <ArrowRight className="size-4" />
                </a>
                <a className={linkOutline} href={repo} target="_blank" rel="noreferrer">
                  Исходный код
                </a>
              </div>
            </motion.div>

            <motion.div id="how" initial={{ opacity: 0, y: 24 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.6, delay: 0.15, ease: [0.23, 1, 0.32, 1] }} className="mt-12 scroll-mt-20 sm:mt-16">
              <Flow />
              <p className="mt-3 text-center text-13 text-muted-foreground">Решение принимается по политике организации до того, как запрос покинет контур. Если проверка не сработала, запрос не уходит наружу.</p>
            </motion.div>

            <dl className="mt-12 grid gap-3 sm:grid-cols-3">
              {facts.map((f, n) => (
                <Reveal key={f.label} delay={n * 0.06}>
                  <div className="h-full rounded-xl border border-border bg-card p-4 shadow-l1">
                    <dt className="sr-only">{f.label}</dt>
                    <dd>
                      <Counter value={f.value} format={f.format} className="text-[1.75rem] font-semibold tracking-tight text-strong" />
                    </dd>
                    <p className="mt-1 text-13 text-muted-foreground">{f.label}</p>
                  </div>
                </Reveal>
              ))}
            </dl>
            <p className="mt-3 text-12 text-muted-foreground">
              Замеры на синтетическом наборе. Запросы, намеренно записанные в обход правил, находятся хуже: 37,5 % из 800. Подробности — в{" "}
              <a className="underline underline-offset-2 hover:text-foreground" href={repo + "/blob/main/docs/zamery.md"} target="_blank" rel="noreferrer">
                отчёте
              </a>
              .
            </p>
          </div>
        </section>

        <section id="features" className="scroll-mt-14 border-y border-border bg-wash">
          <div className={cn(wrap, "py-14 sm:py-20")}>
            <Reveal>
              <h2 className={h2}>Что умеет шлюз</h2>
              <p className="mt-3 max-w-2xl text-15 text-muted-foreground">Контроль данных, доступ и учёт — в одном месте, без изменений в инструментах разработчика.</p>
            </Reveal>
            <ul className="mt-8 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              {features.map((f, n) => (
                <Reveal key={f.title} delay={(n % 3) * 0.05}>
                  <motion.li whileHover={{ y: -3 }} transition={{ duration: 0.18 }} className="group h-full list-none rounded-xl border border-border bg-card p-5 shadow-l1 transition-shadow hover:shadow-l3">
                    <span className="flex size-9 items-center justify-center rounded-lg bg-brand-tint text-brand transition-colors group-hover:bg-brand group-hover:text-white [&_svg]:size-[1.125rem]">{f.icon}</span>
                    <h3 className="mt-3 text-15 font-medium text-strong">{f.title}</h3>
                    <p className="mt-1.5 text-14 leading-relaxed text-muted-foreground">{f.body}</p>
                  </motion.li>
                </Reveal>
              ))}
            </ul>
          </div>
        </section>

        <section id="compare" className={cn(wrap, "scroll-mt-14 py-14 sm:py-20")}>
          <Reveal>
            <h2 className={h2}>Чем Узел отличается от аналогов</h2>
            <p className="mt-3 max-w-2xl text-15 text-muted-foreground">Шлюзы к моделям решают задачи доступа, учёта и наблюдаемости. Узел построен вокруг другой задачи: чувствительные данные не должны покинуть контур, даже когда что-то сломалось.</p>
          </Reveal>
          <Reveal>
            <div className="mt-8 overflow-x-auto rounded-xl border border-border bg-card shadow-l1">
              <table className="w-full min-w-[720px] border-collapse text-13">
                <thead>
                  <tr className="border-b border-border text-left">
                    <th className="sticky left-0 z-10 bg-card px-4 py-3 font-medium text-muted-foreground">Свойство</th>
                    {products.map((p, n) => (
                      <th key={p} className={cn("px-3 py-3 text-center font-medium", n === 0 ? "bg-brand-tint text-foreground" : "text-muted-foreground")}>
                        {p}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {comparison.map((row) => (
                    <tr key={row.name} className="border-b border-border transition-colors last:border-0 hover:bg-accent/40">
                      <th scope="row" className="sticky left-0 z-10 max-w-[320px] bg-card px-4 py-3 text-left font-normal">
                        <span className="block font-medium">{row.name}</span>
                        <span className="mt-0.5 block text-12 text-muted-foreground">{row.hint}</span>
                      </th>
                      {row.marks.map((m, n) => {
                        const v = markView[m];
                        return (
                          <td key={n} className={cn("px-3 py-3 text-center", n === 0 && "bg-brand-tint")}>
                            <span className={cn("inline-flex size-6 items-center justify-center rounded-full", v.className)}>
                              <v.icon className="size-3.5" strokeWidth={2.5} />
                              <span className="sr-only">{v.label}</span>
                            </span>
                          </td>
                        );
                      })}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="mt-3 flex flex-wrap gap-x-5 gap-y-1 text-12 text-muted-foreground">
              {(Object.keys(markView) as Mark[]).map((m) => {
                const v = markView[m];
                return (
                  <span key={m} className="inline-flex items-center gap-1.5">
                    <span className={cn("inline-flex size-4 items-center justify-center rounded-full", v.className)}>
                      <v.icon className="size-2.5" strokeWidth={3} />
                    </span>
                    {v.label}
                  </span>
                );
              })}
              <span>Оценка по открытой документации продуктов в поставке по умолчанию; подробный обзор — в пояснительной записке.</span>
            </div>
          </Reveal>
        </section>

        <section id="roles" className="scroll-mt-14 border-y border-border bg-wash">
          <div className={cn(wrap, "grid gap-8 py-14 sm:py-20 lg:grid-cols-[1fr_1.2fr]")}>
            <Reveal>
              <h2 className={h2}>Каждому — своя часть работы</h2>
              <p className="mt-3 text-15 text-muted-foreground">Права проверяет шлюз, а не панель: роль определяет, какие разделы человек видит и что может менять, и действует сразу после изменения.</p>
              <ul className="mt-6 space-y-3 text-14">
                {["Сбойная модель отключается автоматически и проверяется пробным запросом.", "Несколько экземпляров шлюза делят лимиты и бюджеты через Redis.", "При отказе базы запросы принимаются, журнал дозаписывается после её возврата.", "Настройки из панели действуют на всех экземплярах без перезапуска."].map((t) => (
                  <li key={t} className="flex gap-2.5">
                    <Check className="mt-0.5 size-4 shrink-0 text-local" />
                    {t}
                  </li>
                ))}
              </ul>
            </Reveal>
            <Reveal delay={0.08}>
              <Tabs
                value={role}
                onChange={setRole}
                listClassName="flex-wrap"
                items={roles.map((r) => ({
                  value: r.value,
                  label: r.label,
                  content: (
                    <motion.div initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.2 }} className="rounded-xl border border-border bg-card p-5 shadow-l1">
                      <p className="text-15 font-medium text-strong">{r.lead}</p>
                      <ul className="mt-4 space-y-2.5 text-14 text-muted-foreground">
                        {r.points.map((p) => (
                          <li key={p} className="flex gap-2.5">
                            <span className="mt-2 size-1.5 shrink-0 rounded-full bg-brand" />
                            {p}
                          </li>
                        ))}
                      </ul>
                    </motion.div>
                  ),
                }))}
              />
            </Reveal>
          </div>
        </section>

        <section id="connect" className={cn(wrap, "scroll-mt-14 py-14 sm:py-20")}>
          <div className="grid gap-8 lg:grid-cols-[1fr_1.3fr]">
            <Reveal>
              <h2 className={h2}>Подключение за три шага</h2>
              <ol className="mt-6 space-y-5">
                {steps.map((s, n) => (
                  <li key={s.title} className="flex gap-3">
                    <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-brand-tint text-13 font-semibold tabular-nums text-brand">{n + 1}</span>
                    <div className="min-w-0">
                      <h3 className="text-15 font-medium text-strong">{s.title}</h3>
                      <p className="mt-1 text-14 text-muted-foreground">{s.body}</p>
                      <code className="mt-2 inline-block max-w-full break-all rounded-md bg-muted px-2 py-1 font-mono text-12">{s.code}</code>
                    </div>
                  </li>
                ))}
              </ol>
            </Reveal>
            <Reveal delay={0.08} className="min-w-0">
              <Connect />
            </Reveal>
          </div>
        </section>

        <section className="border-t border-border bg-wash">
          <Reveal className={cn(wrap, "flex flex-col items-center py-14 text-center sm:py-20")}>
            <h2 className={h2}>Посмотрите, как шлюз решает</h2>
            <p className="mt-3 max-w-xl text-15 text-muted-foreground">Откройте панель, вставьте любой текст на странице «Проверка запроса» и увидите решение раньше, чем подключите первый инструмент.</p>
            <div className="mt-7 flex flex-col gap-3 sm:flex-row">
              <a className={linkPrimary} href="/app">
                Открыть панель <ArrowRight className="size-4" />
              </a>
              <a className={linkOutline} href={repo + "#readme"} target="_blank" rel="noreferrer">
                Документация
              </a>
            </div>
          </Reveal>
        </section>
      </main>

      <footer className="border-t border-border">
        <div className={cn(wrap, "flex flex-col gap-2 py-6 text-13 text-muted-foreground sm:flex-row sm:items-center")}>
          <Logo />
          <span className="sm:ml-4">Выпускная квалификационная работа, ДГТУ, направление 09.03.04</span>
          <a className="hover:text-foreground sm:ml-auto" href={repo} target="_blank" rel="noreferrer">
            GitHub
          </a>
        </div>
      </footer>
    </div>
  );
}
