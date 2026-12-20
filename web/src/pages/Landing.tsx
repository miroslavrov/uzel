import { ArrowRight, Check, EyeOff, Gauge, KeyRound, Moon, Network, ScrollText, ShieldCheck, Sun, Workflow } from "lucide-react";
import { useState, type ReactNode } from "react";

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
      <span className="flex size-6 items-center justify-center rounded-md bg-primary text-primary-foreground">
        <Network className="size-3.5" />
      </span>
      Узел
    </span>
  );
}

const linkPrimary =
  "inline-flex h-10 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-14 font-medium text-primary-foreground transition-opacity hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";
const linkOutline =
  "inline-flex h-10 items-center justify-center gap-2 rounded-lg border border-border bg-card px-4 text-14 font-medium transition-colors hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

const decisions = [
  { color: "bg-external", text: "text-external", name: "Во внешнюю модель", when: "В запросе нет чувствительных данных", example: "«Напиши функцию сортировки слиянием»" },
  { color: "bg-mask", text: "text-mask", name: "С маскированием", when: "Найдены персональные данные", example: "ivanov@corp.ru → [EMAIL_1], в ответе возвращается обратно" },
  { color: "bg-local", text: "text-local", name: "В локальную модель", when: "Внутренний документ или кодовое название", example: "«Что с проектом Малахит?» — остаётся в контуре" },
  { color: "bg-block", text: "text-block", name: "Отклонён", when: "Ключ доступа, пароль, закрытый ключ", example: "AKIA… — запрос никуда не отправлен" },
];

const features: { icon: ReactNode; title: string; body: string }[] = [
  { icon: <ShieldCheck />, title: "Проверка до отправки", body: "Правила с проверкой контрольных сумм находят ключи, токены, банковские карты, ИНН, СНИЛС и паспорта. Локальная модель оценивает тексты, в которых правила ничего не нашли." },
  { icon: <EyeOff />, title: "Обратимое маскирование", body: "Чувствительное значение заменяется меткой, а в ответе модели возвращается на место, в том числе в потоковом ответе." },
  { icon: <KeyRound />, title: "Виртуальные ключи", body: "Сотрудники и агенты получают ключи шлюза, а не ключи поставщиков. У ключа свой список моделей, предел запросов и срок действия." },
  { icon: <Gauge />, title: "Лимиты и бюджеты", body: "Предел запросов в минуту и бюджет в рублях на ключ, команду или всю организацию. Исчерпанный бюджет закрывает только внешние модели." },
  { icon: <Workflow />, title: "Резервные цепочки", body: "При сбое модели запрос уходит следующей в цепочке, в том числе модели другого поставщика. Из локальной зоны во внешнюю цепочка не ведёт никогда." },
  { icon: <ScrollText />, title: "Журнал без содержимого", body: "В журнале записано, кто, когда, в какую модель и с каким решением обратился. Тексты запросов и ответов не сохраняются." },
];

const steps = [
  { title: "Запустите шлюз", body: "Одна команда поднимает шлюз, базу, панель и две учебные модели.", code: "docker compose up --build" },
  { title: "Выпустите ключ", body: "В панели: раздел «Ключи», кнопка «Выпустить ключ». Ключ показывается один раз.", code: "uz_4f1c…" },
  { title: "Смените адрес в инструменте", body: "IDE, агент или скрипт работают как раньше: шлюз принимает запросы в формате OpenAI и Anthropic.", code: "OPENAI_BASE_URL=http://localhost:8080/v1" },
];

const facts = [
  { value: "100 %", label: "чувствительных запросов найдено на типовом наборе из 1050" },
  { value: "0,8 мс", label: "добавляет шлюз к запросу в 10 КБ" },
  { value: "0", label: "значений ушло наружу при маскировании на 350 запросах" },
];

export function Landing() {
  const [dark, setDark] = useState(() => document.documentElement.classList.contains("dark"));
  return (
    <div className="min-h-full bg-background text-foreground">
      <header className="sticky top-0 z-10 border-b border-border bg-background/85 backdrop-blur">
        <div className="mx-auto flex h-14 max-w-5xl items-center gap-2 px-4 sm:px-6">
          <Logo />
          <nav className="ml-6 hidden items-center gap-5 text-13 text-muted-foreground sm:flex" aria-label="Разделы страницы">
            <a className="hover:text-foreground" href="#how">Как работает</a>
            <a className="hover:text-foreground" href="#features">Возможности</a>
            <a className="hover:text-foreground" href="#start">Запуск</a>
          </nav>
          <div className="ml-auto flex items-center gap-2">
            <button
              type="button"
              aria-label={dark ? "Включить светлую тему" : "Включить тёмную тему"}
              onClick={() => setDark(toggleTheme())}
              className="flex size-9 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-accent hover:text-foreground [&_svg]:size-4"
            >
              {dark ? <Sun /> : <Moon />}
            </button>
            <a className={linkPrimary + " h-9"} href="/app">
              Войти
            </a>
          </div>
        </div>
      </header>

      <main>
        <section className="mx-auto max-w-5xl px-4 pb-14 pt-14 sm:px-6 sm:pb-20 sm:pt-24">
          <p className="text-13 font-medium text-brand">Шлюз к языковым моделям</p>
          <h1 className="mt-3 max-w-3xl text-balance text-[2rem] font-semibold leading-[1.1] tracking-tight text-strong sm:text-[3.25rem]">
            Языковые модели в разработке — без утечки кода и данных
          </h1>
          <p className="mt-5 max-w-2xl text-pretty text-[1.0625rem] leading-relaxed text-muted-foreground">
            Узел стоит между инструментами разработчика и моделями. Каждый запрос он проверяет до отправки и решает: пропустить во внешнюю модель, замаскировать данные, направить в локальную модель
            или отклонить.
          </p>
          <div className="mt-8 flex flex-col gap-3 sm:flex-row">
            <a className={linkPrimary} href="/app">
              Открыть панель <ArrowRight className="size-4" />
            </a>
            <a className={linkOutline} href={repo} target="_blank" rel="noreferrer">
              Исходный код
            </a>
          </div>
          <dl className="mt-12 grid gap-3 sm:mt-16 sm:grid-cols-3">
            {facts.map((f) => (
              <div key={f.label} className="rounded-xl border border-border bg-card p-4 shadow-l1">
                <dt className="sr-only">{f.label}</dt>
                <dd className="text-[1.75rem] font-semibold tabular-nums tracking-tight text-strong">{f.value}</dd>
                <p className="mt-1 text-13 text-muted-foreground">{f.label}</p>
              </div>
            ))}
          </dl>
          <p className="mt-3 text-12 text-muted-foreground">
            Замеры на синтетическом наборе. Запросы, намеренно записанные в обход правил, находятся хуже: 37,5 % из 800. Подробности — в{" "}
            <a className="underline underline-offset-2 hover:text-foreground" href={repo + "/blob/main/docs/zamery.md"} target="_blank" rel="noreferrer">
              отчёте
            </a>
            .
          </p>
        </section>

        <section id="how" className="scroll-mt-14 border-y border-border bg-wash">
          <div className="mx-auto max-w-5xl px-4 py-14 sm:px-6 sm:py-20">
            <h2 className="text-[1.5rem] font-semibold tracking-tight text-strong sm:text-[1.875rem]">Четыре решения по каждому запросу</h2>
            <p className="mt-3 max-w-2xl text-15 text-muted-foreground">
              Решение принимается по политике организации до того, как запрос покинет контур. Если проверка не сработала, запрос не уходит наружу.
            </p>
            <ol className="mt-8 grid gap-3 sm:grid-cols-2">
              {decisions.map((d) => (
                <li key={d.name} className="rounded-xl border border-border bg-card p-4 shadow-l1">
                  <div className={"flex items-center gap-2 text-14 font-medium " + d.text}>
                    <span className={"size-2 rounded-full " + d.color} />
                    {d.name}
                  </div>
                  <p className="mt-2 text-14">{d.when}</p>
                  <p className="mt-1 break-words text-13 text-muted-foreground">{d.example}</p>
                </li>
              ))}
            </ol>
          </div>
        </section>

        <section id="features" className="scroll-mt-14 mx-auto max-w-5xl px-4 py-14 sm:px-6 sm:py-20">
          <h2 className="text-[1.5rem] font-semibold tracking-tight text-strong sm:text-[1.875rem]">Что умеет шлюз</h2>
          <ul className="mt-8 grid gap-x-8 gap-y-8 sm:grid-cols-2 lg:grid-cols-3">
            {features.map((f) => (
              <li key={f.title}>
                <span className="flex size-9 items-center justify-center rounded-lg bg-brand-tint text-brand [&_svg]:size-[1.125rem]">{f.icon}</span>
                <h3 className="mt-3 text-15 font-medium text-strong">{f.title}</h3>
                <p className="mt-1.5 text-14 leading-relaxed text-muted-foreground">{f.body}</p>
              </li>
            ))}
          </ul>
        </section>

        <section className="border-y border-border bg-wash">
          <div className="mx-auto grid max-w-5xl gap-8 px-4 py-14 sm:px-6 sm:py-20 lg:grid-cols-2">
            <div>
              <h2 className="text-[1.5rem] font-semibold tracking-tight text-strong sm:text-[1.875rem]">Рассчитан на сбои</h2>
              <p className="mt-3 text-15 text-muted-foreground">Шлюз стоит на пути каждого запроса, поэтому отказ любой его зависимости не должен останавливать работу и не должен открывать данные.</p>
            </div>
            <ul className="space-y-3 text-14">
              {[
                "Сбойная модель отключается автоматически и проверяется пробным запросом.",
                "Несколько экземпляров шлюза делят лимиты и бюджеты через Redis.",
                "При отказе базы запросы принимаются, журнал дозаписывается после её возврата.",
                "При остановке экземпляр дожидается запросов в работе, включая потоковые.",
                "Настройки из панели действуют на всех экземплярах без перезапуска.",
              ].map((t) => (
                <li key={t} className="flex gap-2.5">
                  <Check className="mt-0.5 size-4 shrink-0 text-local" />
                  {t}
                </li>
              ))}
            </ul>
          </div>
        </section>

        <section id="start" className="scroll-mt-14 mx-auto max-w-5xl px-4 py-14 sm:px-6 sm:py-20">
          <h2 className="text-[1.5rem] font-semibold tracking-tight text-strong sm:text-[1.875rem]">Запуск за три шага</h2>
          <ol className="mt-8 grid gap-3 lg:grid-cols-3">
            {steps.map((s, i) => (
              <li key={s.title} className="flex flex-col rounded-xl border border-border bg-card p-4 shadow-l1">
                <span className="text-12 tabular-nums text-muted-foreground">Шаг {i + 1}</span>
                <h3 className="mt-1 text-15 font-medium text-strong">{s.title}</h3>
                <p className="mt-1.5 flex-1 text-14 text-muted-foreground">{s.body}</p>
                <code className="mt-4 block overflow-x-auto whitespace-nowrap rounded-lg bg-muted px-3 py-2 font-mono text-12">{s.code}</code>
              </li>
            ))}
          </ol>
          <div className="mt-10 flex flex-col gap-3 sm:flex-row">
            <a className={linkPrimary} href="/app">
              Открыть панель <ArrowRight className="size-4" />
            </a>
            <a className={linkOutline} href={repo + "#readme"} target="_blank" rel="noreferrer">
              Документация
            </a>
          </div>
        </section>
      </main>

      <footer className="border-t border-border">
        <div className="mx-auto flex max-w-5xl flex-col gap-2 px-4 py-6 text-13 text-muted-foreground sm:flex-row sm:items-center sm:px-6">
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
