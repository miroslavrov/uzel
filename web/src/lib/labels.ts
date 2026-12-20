import type { DataClass, Decision, Scope } from "./api";

export const decisionLabel: Record<Decision, string> = {
  external: "Внешняя модель",
  mask: "Маскирование",
  local: "Локальная модель",
  block: "Отклонён",
};

export const decisionShort: Record<Decision, string> = {
  external: "Наружу",
  mask: "С маской",
  local: "Локально",
  block: "Отклонён",
};

export const decisions: Decision[] = ["external", "mask", "local", "block"];

export const classLabel: Record<DataClass, string> = {
  secret: "Секреты",
  personal: "Персональные данные",
  internal: "Внутренние сведения",
  document: "Документы организации",
};

export const classHint: Record<DataClass, string> = {
  secret: "Ключи, токены, пароли, закрытые ключи",
  personal: "ИНН, СНИЛС, паспорт, карты, счета, телефоны",
  internal: "Домены, репозитории, подсети и названия из словаря",
  document: "Тексты, которые детектор на локальной модели отнёс к внутренним документам",
};

export const classes: DataClass[] = ["secret", "personal", "internal", "document"];

export const scopeLabel: Record<Scope, string> = {
  global: "Вся установка",
  key: "Ключ",
  owner: "Владелец",
  team: "Команда",
  project: "Проект",
};

const ruleNames: Record<string, string> = {
  private_key: "закрытый ключ",
  openai_key: "ключ OpenAI",
  anthropic_key: "ключ Anthropic",
  github_token: "токен GitHub",
  gitlab_token: "токен GitLab",
  aws_access_key: "ключ AWS",
  slack_token: "токен Slack",
  google_api_key: "ключ Google",
  telegram_bot_token: "токен Telegram",
  yandex_iam_token: "токен Яндекса",
  yandex_oauth_token: "токен Яндекса",
  jwt: "JWT",
  url_credentials: "пароль в адресе",
  keyword_secret: "секрет рядом с ключевым словом",
  inn: "ИНН",
  snils: "СНИЛС",
  card: "номер карты",
  passport: "паспорт",
  phone: "телефон",
  account: "банковский счёт",
  internal_domain: "внутренний домен",
  internal_repo: "внутренний репозиторий",
  internal_address: "внутренний адрес",
  codename: "кодовое название",
  custom_regex: "правило организации",
  detector: "внутренний документ",
};

export const ruleLabel = (rule: string) => ruleNames[rule] ?? rule;

// Причина решения: «secret:jwt,personal:inn» → «JWT, ИНН».
export function reasonLabel(reason: string) {
  if (!reason || reason === "clean") return "Ничего не найдено";
  if (reason === "check_error:detector") return "Сбой детектора";
  if (reason.startsWith("check_error")) return "Сбой проверки";
  return reason
    .split(",")
    .map((r) => (r === "…" ? r : ruleLabel(r.split(":")[1] ?? r)))
    .join(", ");
}

const errorNames: Record<string, string> = {
  blocked_by_policy: "Отклонён политикой",
  no_local_model: "Локальная модель не настроена",
  model_not_found: "Модель не подключена",
  model_not_allowed: "Модель не разрешена ключу",
  rate_limit_exceeded: "Превышен предел запросов",
  budget_exceeded: "Исчерпан бюджет",
  upstream_error: "Ошибка модели",
  invalid_json: "Некорректный запрос",
  request_too_large: "Слишком большой запрос",
  storage_unavailable: "Хранилище недоступно",
};
export const errorLabel = (code: string) => errorNames[code] ?? code;
