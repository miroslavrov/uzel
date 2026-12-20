import { ArrowRight, Boxes } from "lucide-react";
import { Card, Empty, ErrorNote, Loading, Page, Pill, Row } from "../components/ui";
import { api } from "../lib/api";
import { useEffect } from "react";
import { useData } from "../lib/useData";
import { rub } from "../lib/utils";

export function Models() {
  const { data, error, reload } = useData(api.models, []);
  // Состояние моделей меняется само, без действий администратора.
  useEffect(() => {
    const t = setInterval(reload, 5000);
    return () => clearInterval(t);
  }, [reload]);
  return (
    <Page
      title="Модели"
      description={
        <>
          Модели подключаются в файле настроек шлюза. {data?.mode === "local_only" ? "Установка работает в режиме «только локальные модели»: внешние модели исключены из реестра." : "Локальные модели работают внутри контура, внешние — у поставщика."}
        </>
      }
    >
      <ErrorNote>{error}</ErrorNote>
      {data && (
        <Card className="divide-y divide-border">
          <Row label="Детектор внутренних документов" hint="Локальная модель оценивает тексты, в которых жёсткие правила ничего не нашли.">
            <Pill tone={data.detector ? "green" : "muted"}>{data.detector ? "Включён" : "Выключен"}</Pill>
          </Row>
          <Row label="Состояние моделей" hint="Модель, которая несколько раз подряд не ответила, временно отключается: запросы идут резервной модели той же зоны. Каждый экземпляр шлюза следит за моделями сам, здесь показано состояние на экземпляре, который ответил панели.">
            <Pill tone={data.models.some((m) => data.states?.[m.id] === "open") ? "red" : "green"}>
              {data.models.some((m) => data.states?.[m.id] === "open") ? "Есть сбои" : "Сбоев нет"}
            </Pill>
          </Row>
          <Row label="Компонент исходящих соединений" hint="Внешние модели вызываются только через прокси со списком разрешённых адресов.">
            <Pill tone={data.egress ? "green" : "muted"}>{data.egress ? "Подключён" : "Не используется"}</Pill>
          </Row>
        </Card>
      )}
      {!data ? (
        !error && <Loading />
      ) : data.models.length === 0 ? (
        <Card>
          <Empty icon={<Boxes />} title="Модели не подключены" hint="Добавьте модели в раздел models файла настроек и перезапустите шлюз." />
        </Card>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2">
          {data.models.map((m) => (
            <Card key={m.id} className="p-4">
              <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate text-14 font-medium">{m.id}</span>
                {m.disabled && <Pill tone="orange">Отключена</Pill>}
                {!m.disabled && data.states?.[m.id] === "open" && (
                  <Pill tone="red" className="cursor-help">
                    <span title="Модель несколько раз подряд не ответила. Шлюз не отправляет ей запросы и скоро проверит её снова.">Не отвечает</span>
                  </Pill>
                )}
                {!m.disabled && data.states?.[m.id] === "half_open" && <Pill tone="orange">Проверяется</Pill>}
                {!m.disabled && data.states?.[m.id] === "closed" && <Pill tone="green">Работает</Pill>}
                <Pill tone={m.zone === "local" ? "green" : "blue"}>{m.zone === "local" ? "Локальная" : "Внешняя"}</Pill>
              </div>
              <div className="mt-1 truncate font-mono text-12 text-muted-foreground">{m.base_url}</div>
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
              {m.upstream_model && m.upstream_model !== m.id && <div className="mt-3 text-12 text-muted-foreground">У поставщика: {m.upstream_model}</div>}
              {!!m.fallback?.length && (
                <div className="mt-3 flex flex-wrap items-center gap-1.5 text-12 text-muted-foreground">
                  При сбое
                  {m.fallback.map((f) => (
                    <span key={f} className="flex items-center gap-1.5">
                      <ArrowRight className="size-3" />
                      <Pill>{f}</Pill>
                    </span>
                  ))}
                </div>
              )}
            </Card>
          ))}
        </div>
      )}
    </Page>
  );
}
