package rules

import (
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func mustEngine(t *testing.T, d Dictionary) *Engine {
	t.Helper()
	e, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func rulesOf(fs []Finding) map[string]bool {
	m := map[string]bool{}
	for _, f := range fs {
		m[f.Rule] = true
	}
	return m
}

func TestScanFinds(t *testing.T) {
	e := mustEngine(t, Dictionary{
		Domains:   []string{"corp.example.ru"},
		Repos:     []string{"git.corp.example.ru/platform/billing"},
		Subnets:   []string{"10.20.0.0/16"},
		Codenames: []string{"Байкал"},
		Regexes:   []string{`PRJ-\d{4}`},
	})
	cases := []struct {
		name, text, rule string
	}{
		{"закрытый ключ", "-----BEGIN RSA PRIVATE KEY-----\nMIIE", "private_key"},
		{"ключ OpenAI", "ключ sk-proj-abcdefghijklmnopqrstuvwx1234", "openai_key"},
		{"токен GitHub", "export GH=ghp_abcdefghijklmnopqrstuvwxyz0123456789", "github_token"},
		{"ключ AWS", "AKIAIOSFODNN7EXAMPLE", "aws_access_key"},
		{"токен Telegram", "бот 1234567890:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw1", "telegram_bot_token"},
		{"JWT", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NSJ9.c2lnbmF0dXJlMTIz", "jwt"},
		{"учётные данные в адресе", "postgres://app:Zx9!qLm2@db.internal:5432/main", "url_credentials"},
		{"пароль по ключевому слову", "пароль: Leto2024!Kazan", "keyword_secret"},
		{"api_key в коде", `api_key = "9f8a7b6c5d4e3f2a1b0c"`, "keyword_secret"},
		{"ИНН 12 цифр", "500100732259", "inn"},
		{"ИНН 10 цифр с контекстом", "ИНН организации 7707083893", "inn"},
		{"СНИЛС", "112-233-445 95", "snils"},
		{"СНИЛС слитно", "СНИЛС 11223344595", "snils"},
		{"карта", "оплатил картой 4276 3800 1234 5679", "card"},
		{"паспорт", "паспорт серия 45 08 № 123456", "passport"},
		{"телефон", "звоните +7 (918) 555-12-34", "phone"},
		{"счёт", "р/с 40702810900000000001", "account"},
		{"внутренний домен", "стенд на api.corp.example.ru упал", "internal_domain"},
		{"внутренний репозиторий", "клонируй git.corp.example.ru/platform/billing", "internal_repo"},
		{"внутренний адрес", "подключись к 10.20.31.7", "internal_address"},
		{"кодовое название", "по проекту «байкал» сроки сдвинулись", "codename"},
		{"своё выражение", "задача PRJ-1042", "custom_regex"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := rulesOf(e.Scan(c.text))
			if !got[c.rule] {
				t.Fatalf("правило %s не сработало на %q, сработали: %v", c.rule, c.text, got)
			}
		})
	}
}

func TestScanClean(t *testing.T) {
	e := mustEngine(t, Dictionary{Codenames: []string{"Байкал"}, Subnets: []string{"10.20.0.0/16"}})
	cases := []string{
		"Как отсортировать срез строк в Go?",
		"password = os.Getenv(\"DB_PASSWORD\")",
		"token: string",
		"const apiKey = process.env.API_KEY",
		"postgres://user:password@localhost:5432/db",
		"postgres://app:${DB_PASS}@db:5432/main",
		"Тестовая карта 4111 1111 1111 1111 для проверки оплаты",
		"В формате ИНН 10 или 12 цифр, например 1234567890",
		"номер заказа 7707083893",
		"timestamp 1734700000000 и id 20241220153000",
		"Прибайкальский район",
		"сервер 192.168.1.10",
		"Телефон доверия: 8 800",
	}
	for _, c := range cases {
		if got := e.Scan(c); len(got) != 0 {
			t.Errorf("ложное срабатывание на %q: %+v", c, got)
		}
	}
}

func TestScanDecoded(t *testing.T) {
	e := mustEngine(t, Dictionary{})
	secret := "token=ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	for name, enc := range map[string]string{
		"base64": base64.StdEncoding.EncodeToString([]byte(secret)),
		"hex":    hex.EncodeToString([]byte(secret)),
	} {
		fs := e.Scan("вот данные: " + enc)
		found := false
		for _, f := range fs {
			if f.Rule == "github_token" && f.Decoded {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: закодированный токен не найден: %+v", name, fs)
		}
	}
}

func TestChecksums(t *testing.T) {
	if !validINN10("7707083893") || validINN10("7707083894") {
		t.Error("ИНН 10")
	}
	if !validINN12("500100732259") || validINN12("500100732250") {
		t.Error("ИНН 12")
	}
	if !validSNILS("11223344595") || validSNILS("11223344596") {
		t.Error("СНИЛС")
	}
	if !luhn("4276380012345679") || luhn("4276380012345674") {
		t.Error("Луна")
	}
	if !accountMatchesBIK("БИК 044525225", "40702810938000000001") {
		t.Error("счёт по БИК")
	}
}

func TestBadDictionary(t *testing.T) {
	if _, err := New(Dictionary{Regexes: []string{"("}}); err == nil {
		t.Error("ожидалась ошибка регулярного выражения")
	}
	if _, err := New(Dictionary{Subnets: []string{"10.0.0.0/99"}}); err == nil {
		t.Error("ожидалась ошибка подсети")
	}
}

func TestEvasions(t *testing.T) {
	e, err := New(Dictionary{Domains: []string{"corp.example.ru"}, Codenames: []string{"Гранит"}})
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"карта 4276.3800.1234.5679":              "card",
		"открой jira[.]corp[.]example[.]ru":      "internal_domain",
		"адрес wiki(.)corp[dot]example.ru":       "internal_domain",
		"сроки запуска Гранита сдвинулись":       "codename",
		"работаем над «Гранитом»":                "codename",
		"гранитный карьер":                       "",
		"password: L9kTNNk8NQ!688":               "keyword_secret",
		"горячая линия, телефон 8 800 555-35-35": "",
		"мой телефон 8 912 555-35-35":            "phone",
		"версия 1.2.3.4 и адрес docs.example.ru": "",
	} {
		got := ""
		if f := e.Scan(text); len(f) > 0 {
			got = f[0].Rule
		}
		if got != want {
			t.Errorf("%q: получено %q, ожидалось %q", text, got, want)
		}
	}
}
