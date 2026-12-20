import { Check } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Button, Card, ErrorNote, Loading, Page, Pill, Row, Section, Segmented, Select, TagInput } from "../components/ui";
import { api, type DataClass, type Decision, type Dictionary, type Policy } from "../lib/api";
import { classes, classHint, classLabel, decisionShort } from "../lib/labels";
import { useSession } from "../lib/session";
import { useData } from "../lib/useData";
import { fmtDateTime } from "../lib/utils";

const dot: Record<Decision, string> = {
  external: "var(--external)",
  mask: "var(--mask)",
  local: "var(--local)",
  block: "var(--block)",
};
const actionItems = (["external", "mask", "local", "block"] as Decision[]).map((d) => ({ value: d, label: decisionShort[d], dot: dot[d] }));

type Draft = Omit<Policy, "version" | "dictionary"> & {
  dictionary: Record<keyof Dictionary, string[]>;
};

const dictFields: {
  key: keyof Dictionary;
  label: string;
  hint: string;
  placeholder: string;
  mono?: boolean;
}[] = [
  {
    key: "codenames",
    label: "Кодовые названия",
    hint: "Названия проектов, продуктов и заказчиков, которые не должны покидать контур.",
    placeholder: "Гранит",
  },
  {
    key: "domains",
    label: "Внутренние домены",
    hint: "Срабатывает на сам домен и на все его поддомены.",
    placeholder: "corp.example.ru",
    mono: true,
  },
  {
    key: "repos",
    label: "Внутренние репозитории",
    hint: "Адреса или их начало.",
    placeholder: "git.corp.example.ru/platform",
    mono: true,
  },
  {
    key: "subnets",
    label: "Внутренние подсети",
    hint: "В записи CIDR.",
    placeholder: "10.20.0.0/16",
    mono: true,
  },
  {
    key: "regexes",
    label: "Свои правила",
    hint: "Регулярные выражения в синтаксисе RE2, например номер договора.",
    placeholder: "ДГ-\\d{6}",
    mono: true,
  },
];

function toDraft(p: Policy): Draft {
  const d = p.dictionary ?? ({} as Dictionary);
  return {
    actions: { ...p.actions },
    on_error: p.on_error,
    local_model: p.local_model ?? "",
    dictionary: {
      domains: d.domains ?? [],
      repos: d.repos ?? [],
      subnets: d.subnets ?? [],
      codenames: d.codenames ?? [],
      regexes: d.regexes ?? [],
    },
  };
}

export function PolicyPage() {
  const admin = useSession().can("policy.write");
  const policy = useData(api.policy, []);
  const models = useData(api.models, []);
  const history = useData(api.policyHistory, []);
  const [draft, setDraft] = useState<Draft>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (policy.data) setDraft(toDraft(policy.data));
  }, [policy.data]);

  const dirty = useMemo(() => !!draft && !!policy.data && JSON.stringify(draft) !== JSON.stringify(toDraft(policy.data)), [draft, policy.data]);
  const localModels = models.data?.models.filter((m) => m.zone === "local" && !m.disabled) ?? [];

  if (!draft || !policy.data) {
    return (
      <Page title="Политика">
        <ErrorNote>{policy.error}</ErrorNote>
        {!policy.error && <Loading />}
      </Page>
    );
  }

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const p = await api.savePolicy(draft);
      policy.setData(p);
      history.reload();
      setSaved(true);
      setTimeout(() => setSaved(false), 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  const setAction = (c: DataClass, a: Decision) => setDraft({ ...draft, actions: { ...draft.actions, [c]: a } });

  return (
    <Page
      title="Политика"
      description="Что шлюз делает с запросом, в котором нашлись чувствительные данные. Если сработало несколько правил, применяется самое строгое действие."
      actions={
        <>
          <Pill>Версия {policy.data.version}</Pill>
          {admin && dirty && (
            <Button variant="outline" onClick={() => setDraft(toDraft(policy.data!))}>
              Сбросить
            </Button>
          )}
          {admin ? (
            <Button busy={busy} disabled={!dirty} onClick={save}>
              {saved && <Check />}
              {saved ? "Сохранено" : "Сохранить"}
            </Button>
          ) : (
            <Pill>Только просмотр</Pill>
          )}
        </>
      }
    >
      <ErrorNote>{error}</ErrorNote>

      <Section title="Действия по классам данных">
        <fieldset disabled={!admin} className="min-w-0">
        <Card className="divide-y divide-border">
          {classes.map((c) => (
            <Row key={c} label={classLabel[c]} hint={classHint[c]}>
              <Segmented label={classLabel[c]} value={draft.actions[c]} onChange={(a) => setAction(c, a)} items={actionItems} />
            </Row>
          ))}
        </Card>
        </fieldset>
        <p className="mt-2 text-12 text-muted-foreground">
          «С маской»: найденные значения заменяются метками вида [[ИНН_1]], внешняя модель видит только метки, а в ответе значения возвращаются на место. Документ целиком меткой не заменить, поэтому для документов это действие работает как «Локально».
        </p>
      </Section>

      <Section title="Надёжность">
        <fieldset disabled={!admin} className="min-w-0">
        <Card className="divide-y divide-border">
          <Row label="Если проверка не сработала" hint="Сбой проверки нельзя считать «чистым» запросом, поэтому отправка наружу здесь недоступна.">
            <Segmented
              label="Действие при сбое проверки"
              value={draft.on_error}
              onChange={(v) => setDraft({ ...draft, on_error: v })}
              items={[
                { value: "local", label: "Локально", dot: dot.local },
                { value: "block", label: "Отклонить", dot: dot.block },
              ]}
            />
          </Row>
          <Row label="Локальная модель" hint="Сюда уходят запросы с чувствительными данными, адресованные внешней модели.">
            <Select aria-label="Локальная модель" value={draft.local_model} onChange={(e) => setDraft({ ...draft, local_model: e.target.value })} className="w-full sm:w-56">
              <option value="">Не выбрана — отклонять</option>
              {localModels.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.id}
                </option>
              ))}
            </Select>
          </Row>
        </Card>
        </fieldset>
      </Section>

      <Section title="Словарь организации" description="Всё, что считается внутренними сведениями. Значение добавляется клавишей Enter.">
        <fieldset disabled={!admin} className="min-w-0">
        <Card className="divide-y divide-border">
          {dictFields.map((f) => (
            <div key={f.key} className="space-y-2 px-4 py-3.5">
              <div>
                <div className="text-14">{f.label}</div>
                <div className="mt-0.5 text-13 text-muted-foreground">{f.hint}</div>
              </div>
              <TagInput
                mono={f.mono}
                placeholder={f.placeholder}
                value={draft.dictionary[f.key]}
                onChange={(v) =>
                  setDraft({
                    ...draft,
                    dictionary: { ...draft.dictionary, [f.key]: v },
                  })
                }
              />
            </div>
          ))}
        </Card>
        </fieldset>
      </Section>

      <Section title="История версий" description="Каждое сохранение создаёт новую версию. Номер версии записывается в журнал вместе с решением.">
        <Card className="divide-y divide-border">
          {history.data?.map((v) => (
            <div key={v.policy.version} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 px-4 py-2.5 text-13">
              <span className="w-20 font-medium">Версия {v.policy.version}</span>
              <span className="flex-1 whitespace-nowrap text-muted-foreground">{v.author === "config" ? "из файла настроек" : "изменена в панели"}</span>
              <span className="tabular-nums text-muted-foreground">{fmtDateTime(v.created_at)}</span>
            </div>
          ))}
        </Card>
      </Section>
    </Page>
  );
}
