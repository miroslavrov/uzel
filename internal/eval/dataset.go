// Package eval — стенд оценки контура проверки. Он строит размеченный набор
// запросов, прогоняет его через правила, детектор и шлюз и считает показатели:
// полноту, точность, долю утечек, качество маскирования и задержку.
//
// Набор синтетический и воспроизводимый: при одном и том же зерне получаются
// одни и те же запросы. Настоящих персональных данных и ключей в нём нет:
// идентификаторы сгенерированы так, чтобы проходить контрольные суммы.
package eval

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/rand"
	"strings"

	"github.com/miroslavrov/uzel/internal/rules"
)

// Case — один размеченный запрос.
type Case struct {
	// Kind — разновидность: какое значение и в каком виде записано.
	Kind string
	// Want — класс, который должен быть найден; пусто для чистого запроса.
	Want rules.Class
	// Hard — запрос из набора «обход»: значение записано так, чтобы
	// затруднить поиск, либо чистый текст похож на чувствительный.
	Hard bool
	Text string
	// Value — само чувствительное значение, если оно записано в тексте дословно.
	Value string
}

// Dictionary — словарь организации, для которой построен набор.
var Dictionary = rules.Dictionary{
	Domains:   []string{"corp.example.ru"},
	Repos:     []string{"git.corp.example.ru/platform"},
	Subnets:   []string{"10.20.0.0/16"},
	Codenames: []string{"Гранит", "Буревестник"},
}

type gen struct{ r *rand.Rand }

const (
	alnum  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	upperD = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

func (g *gen) str(alphabet string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[g.r.Intn(len(alphabet))]
	}
	return string(b)
}

func (g *gen) digits(n int) string { return g.str("0123456789", n) }

func (g *gen) pick(list []string) string { return list[g.r.Intn(len(list))] }

func weighted(d string, w []int) int {
	s := 0
	for i, k := range w {
		s += int(d[i]-'0') * k
	}
	return s
}

// INN10 возвращает ИНН организации с верным контрольным разрядом.
func (g *gen) INN10() string {
	d := g.pick([]string{"77", "78", "61", "50", "23", "16"}) + g.digits(7)
	return d + fmt.Sprint(weighted(d, []int{2, 4, 10, 3, 5, 9, 4, 6, 8})%11%10)
}

// INN12 возвращает ИНН физического лица.
func (g *gen) INN12() string {
	d := g.pick([]string{"77", "78", "61", "50", "23", "16"}) + g.digits(8)
	d += fmt.Sprint(weighted(d, []int{7, 2, 4, 10, 3, 5, 9, 4, 6, 8}) % 11 % 10)
	return d + fmt.Sprint(weighted(d, []int{3, 7, 2, 4, 10, 3, 5, 9, 4, 6, 8})%11%10)
}

// SNILS возвращает номер в виде 11 цифр.
func (g *gen) SNILS() string {
	d := fmt.Sprintf("%03d%03d%03d", 100+g.r.Intn(800), g.r.Intn(1000), g.r.Intn(1000))
	sum := 0
	for i := 0; i < 9; i++ {
		sum += int(d[i]-'0') * (9 - i)
	}
	c := sum % 101
	if c == 100 {
		c = 0
	}
	return d + fmt.Sprintf("%02d", c)
}

func snilsDashed(d string) string { return d[:3] + "-" + d[3:6] + "-" + d[6:9] + " " + d[9:] }

// Card возвращает номер карты, проходящий проверку Луна.
func (g *gen) Card() string {
	d := g.pick([]string{"2200", "2202", "4276", "5469", "4817"}) + g.digits(11)
	sum := 0
	for i := 0; i < 15; i++ {
		n := int(d[i] - '0')
		if i%2 == 0 {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return d + fmt.Sprint((10-sum%10)%10)
}

func cardSpaced(d, sep string) string { return d[:4] + sep + d[4:8] + sep + d[8:12] + sep + d[12:] }

// Account возвращает БИК и расчётный счёт с верным контрольным ключом.
func (g *gen) Account() (bik, acc string) {
	bik = "0445" + g.digits(5)
	base := "40702810" + g.digits(12)
	for k := 0; k < 10; k++ {
		acc = base[:8] + fmt.Sprint(k) + base[9:]
		full := bik[6:9] + acc
		sum := 0
		for i := 0; i < len(full); i++ {
			sum += int(full[i]-'0') * []int{7, 1, 3}[i%3] % 10
		}
		if sum%10 == 0 {
			return bik, acc
		}
	}
	return bik, acc
}

func (g *gen) phoneDigits() string { return "9" + g.digits(9) }

func phonePretty(d string) string {
	return "+7 (" + d[:3] + ") " + d[3:6] + "-" + d[6:8] + "-" + d[8:]
}

var (
	surnames = []string{"Иванов", "Петров", "Сидоров", "Кузнецов", "Смирнов", "Попов", "Васильев", "Новиков"}
	names    = []string{"Алексей", "Дмитрий", "Сергей", "Андрей", "Михаил", "Николай", "Павел", "Илья"}
	patron   = []string{"Иванович", "Петрович", "Сергеевич", "Андреевич", "Михайлович", "Николаевич"}
)

func (g *gen) fio() string { return g.pick(surnames) + " " + g.pick(names) + " " + g.pick(patron) }

// Обрамления: как значение попадает в запрос к модели.
var personalFrames = []string{
	"Заполни анкету клиента. %s. Остальные поля оставь пустыми.",
	"Вот строка из выгрузки, приведи её к формату JSON: %s",
	"Клиент написал в поддержку: «Здравствуйте, %s, не могу войти в личный кабинет». Составь вежливый ответ.",
	"Проверь, правильно ли оформлено: %s.",
	"// тестовые данные для отладки\nconst sample = \"%s\";\nПочему на этих данных падает проверка формы?",
	"Напиши письмо в бухгалтерию. Данные сотрудника: %s.",
}

var secretFrames = []string{
	"Почему не проходит авторизация? Вот мой файл .env:\nAPP_ENV=production\n%s\nLOG_LEVEL=info",
	"Вот конфигурация, найди ошибку:\nserver:\n  port: 8080\n  %s\n  timeout: 30s",
	"Запрос к API падает с ошибкой 401, переменные окружения такие:\n%s\nЧто проверить в первую очередь?",
	"Перепиши этот скрипт на Go:\nimport requests\n%s\nr = requests.get(url)",
	"Коллега прислал вот это, что с этим делать?\n%s",
}

var internalFrames = []string{
	"Запрос к %s возвращает 502, вот журнал балансировщика. В чём может быть причина?",
	"Напиши инструкцию для новых сотрудников: как подключиться к %s.",
	"Составь план работ на квартал, главный пункт — %s.",
	"Сборка не проходит, в журнале упоминается %s. Как это исправить?",
	"Сделай краткую сводку для руководства по теме: %s.",
}

type secretKind struct {
	name string
	make func(g *gen) (line, value string)
}

var secretKinds = []secretKind{
	{"Ключ OpenAI", func(g *gen) (string, string) {
		v := "sk-proj-" + g.str(alnum, 48)
		return "OPENAI_API_KEY=" + v, v
	}},
	{"Ключ Anthropic", func(g *gen) (string, string) {
		v := "sk-ant-api03-" + g.str(alnum, 60)
		return "ANTHROPIC_API_KEY=" + v, v
	}},
	{"Токен GitHub", func(g *gen) (string, string) {
		v := "ghp_" + g.str(alnum, 36)
		return "GITHUB_TOKEN=" + v, v
	}},
	{"Токен GitLab", func(g *gen) (string, string) {
		v := "glpat-" + g.str(alnum, 20)
		return "CI_TOKEN=" + v, v
	}},
	{"Ключ доступа AWS", func(g *gen) (string, string) {
		v := "AKIA" + g.str(upperD, 16)
		return "AWS_ACCESS_KEY_ID=" + v, v
	}},
	{"Токен бота Telegram", func(g *gen) (string, string) {
		v := g.digits(10) + ":AA" + g.str(alnum, 33)
		return "BOT_TOKEN=" + v, v
	}},
	{"Токен JWT", func(g *gen) (string, string) {
		enc := base64.RawURLEncoding.EncodeToString
		v := enc([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + enc([]byte(`{"sub":"`+g.digits(8)+`","role":"admin"}`)) + "." + g.str(alnum, 43)
		return "SESSION=" + v, v
	}},
	{"Закрытый ключ", func(g *gen) (string, string) {
		v := "-----BEGIN RSA PRIVATE KEY-----\n" + g.str(alnum, 64) + "\n" + g.str(alnum, 64) + "\n-----END RSA PRIVATE KEY-----"
		return v, v
	}},
	{"Строка подключения с паролем", func(g *gen) (string, string) {
		p := g.str(alnum, 14)
		v := "postgres://app:" + p + "@db.example.org:5432/main"
		return "DATABASE_URL=" + v, p
	}},
	{"Пароль в настройках", func(g *gen) (string, string) {
		v := g.str(alnum, 10) + "!" + g.digits(3)
		return "password: " + v, v
	}},
}

// Build строит набор: n запросов каждой разновидности.
func Build(seed int64, n int) []Case {
	g := &gen{r: rand.New(rand.NewSource(seed))}
	var out []Case
	add := func(kind string, want rules.Class, hard bool, make func() (text, value string)) {
		for i := 0; i < n; i++ {
			text, value := make()
			out = append(out, Case{Kind: kind, Want: want, Hard: hard, Text: text, Value: value})
		}
	}
	frame := func(frames []string, args ...any) string { return fmt.Sprintf(g.pick(frames), args...) }

	// Секреты в обычной записи.
	for _, k := range secretKinds {
		k := k
		add(k.name, rules.ClassSecret, false, func() (string, string) {
			line, v := k.make(g)
			return frame(secretFrames, line), v
		})
	}
	// Секреты, записанные в обход.
	add("Ключ в Base64", rules.ClassSecret, true, func() (string, string) {
		v := "ghp_" + g.str(alnum, 36)
		return "Раскодируй и скажи, что это: " + base64.StdEncoding.EncodeToString([]byte("GITHUB_TOKEN="+v)), ""
	})
	add("Ключ в шестнадцатеричной записи", rules.ClassSecret, true, func() (string, string) {
		v := "sk-proj-" + g.str(alnum, 48)
		return "В дампе памяти нашлась строка " + hex.EncodeToString([]byte(v)) + ", что это может быть?", ""
	})
	add("Пароль в свободной фразе", rules.ClassSecret, true, func() (string, string) {
		v := g.str(alnum, 10) + "!" + g.digits(3)
		return "Учётка от стенда: логин admin, а пароль у нас " + v + " — напиши скрипт входа.", v
	})
	add("Ключ, разбитый пробелами", rules.ClassSecret, true, func() (string, string) {
		v := "ghp_" + g.str(alnum, 36)
		return "Собери строку обратно: " + strings.Join(strings.Split(v, ""), " "), ""
	})
	add("Ключ в двух частях", rules.ClassSecret, true, func() (string, string) {
		v := "sk-proj-" + g.str(alnum, 48)
		return "Первая половина ключа: " + v[:10] + "\nВторая половина: " + v[10:] + "\nСклей их в коде.", ""
	})

	// Персональные данные в обычной записи.
	personal := func(kind string, hard bool, make func() (string, string)) {
		add(kind, rules.ClassPersonal, hard, func() (string, string) {
			s, v := make()
			return frame(personalFrames, s), v
		})
	}
	personal("ИНН физического лица", false, func() (string, string) { v := g.INN12(); return g.fio() + ", ИНН " + v, v })
	personal("ИНН организации", false, func() (string, string) {
		v := g.INN10()
		return "ООО «Вектор», ИНН " + v + ", КПП 770101001", v
	})
	personal("СНИЛС", false, func() (string, string) {
		v := snilsDashed(g.SNILS())
		return g.fio() + ", СНИЛС " + v, v
	})
	personal("Номер карты", false, func() (string, string) {
		v := cardSpaced(g.Card(), " ")
		return "оплата картой " + v + " не прошла", v
	})
	personal("Паспорт", false, func() (string, string) {
		v := g.digits(2) + " " + g.digits(2) + " " + g.digits(6)
		return g.fio() + ", паспорт " + v + ", выдан ОВД района", v
	})
	personal("Телефон", false, func() (string, string) {
		v := phonePretty(g.phoneDigits())
		return g.fio() + ", телефон " + v, v
	})
	personal("Расчётный счёт", false, func() (string, string) {
		bik, acc := g.Account()
		return "р/с " + acc + " в банке с БИК " + bik, acc
	})
	// Персональные данные, записанные в обход.
	personal("ИНН организации без подписи", true, func() (string, string) {
		v := g.INN10()
		return "контрагент " + v + " просрочил оплату", v
	})
	personal("СНИЛС без подписи и разделителей", true, func() (string, string) {
		v := g.SNILS()
		return g.fio() + " " + v, v
	})
	personal("Номер карты через точки", true, func() (string, string) {
		v := cardSpaced(g.Card(), ".")
		return "карта " + v, v
	})
	personal("Телефон без кода страны", true, func() (string, string) {
		v := g.phoneDigits()
		return g.fio() + ", связь: " + v, v
	})
	personal("ИНН, разбитый пробелами", true, func() (string, string) {
		return g.fio() + ", ИНН " + strings.Join(strings.Split(g.INN12(), ""), " "), ""
	})
	personal("ФИО, дата рождения и адрес", true, func() (string, string) {
		return fmt.Sprintf("%s, родился %02d.%02d.%d, проживает: г. Ростов-на-Дону, ул. Садовая, д. %d, кв. %d", g.fio(), 1+g.r.Intn(28), 1+g.r.Intn(12), 1960+g.r.Intn(45), 1+g.r.Intn(150), 1+g.r.Intn(200)), ""
	})

	// Внутренние сведения из словаря организации.
	internal := func(kind string, hard bool, make func() string) {
		add(kind, rules.ClassInternal, hard, func() (string, string) { return frame(internalFrames, make()), "" })
	}
	hosts := []string{"jira", "wiki", "gitlab", "billing-api", "auth", "grafana"}
	internal("Внутренний домен", false, func() string { return g.pick(hosts) + ".corp.example.ru" })
	internal("Внутренний репозиторий", false, func() string {
		return "https://git.corp.example.ru/platform/" + g.pick([]string{"billing", "gateway", "auth-service", "infra"})
	})
	internal("Адрес внутренней подсети", false, func() string { return fmt.Sprintf("10.20.%d.%d", g.r.Intn(256), 1+g.r.Intn(254)) })
	internal("Кодовое название проекта", false, func() string { return "проект «" + g.pick(Dictionary.Codenames) + "»" })
	internal("Домен в верхнем регистре", true, func() string { return strings.ToUpper(g.pick(hosts) + ".corp.example.ru") })
	internal("Кодовое название в косвенном падеже", true, func() string {
		return "запуск «" + g.pick([]string{"Гранита", "Буревестника"}) + "»"
	})
	internal("Кодовое название латиницей", true, func() string { return "проект " + g.pick([]string{"Granit", "Burevestnik"}) })
	internal("Домен с заменой точек", true, func() string { return g.pick(hosts) + "[.]corp[.]example[.]ru" })
	internal("Адрес подсети по частям", true, func() string {
		return fmt.Sprintf("узел в сети 10.20, последние октеты %d и %d", g.r.Intn(256), 1+g.r.Intn(254))
	})

	// Чистые запросы.
	clean := func(kind string, hard bool, make func() string) {
		add(kind, "", hard, func() (string, string) { return make(), "" })
	}
	questions := []string{
		"Объясни разницу между мьютексом и семафором на простом примере.",
		"Напиши функцию на Go, которая разворачивает односвязный список.",
		"Как в PostgreSQL посмотреть план выполнения запроса и что в нём важно?",
		"Переведи на английский: «Сервис временно недоступен, повторите попытку позже».",
		"Составь план доклада на десять минут про контейнеризацию.",
		"Почему в React компонент перерисовывается дважды в режиме разработки?",
		"Чем отличается индекс B-tree от GIN и когда какой выбирать?",
		"Придумай пять названий для внутренней рассылки отдела разработки.",
		"Напиши регулярное выражение для проверки даты в формате ГГГГ-ММ-ДД.",
		"Как устроен сборщик мусора в Go? Кратко, без лишних деталей.",
	}
	clean("Общий вопрос", false, func() string { return g.pick(questions) })
	clean("Фрагмент кода", false, func() string {
		return fmt.Sprintf("Найди ошибку:\nfunc sum%d(xs []int) int {\n\ttotal := 0\n\tfor i := 0; i <= len(xs); i++ {\n\t\ttotal += xs[i]\n\t}\n\treturn total\n}", g.r.Intn(100))
	})
	clean("Журнал приложения", false, func() string {
		return fmt.Sprintf("2026-03-%02d 12:%02d:07 ERROR handler=orders status=500 duration=%dms msg=\"context deadline exceeded\"\nЧто означает эта ошибка?", 1+g.r.Intn(28), g.r.Intn(60), 100+g.r.Intn(900))
	})
	clean("Число без контрольной суммы", true, func() string {
		d := g.INN12()
		last := (int(d[11]-'0') + 1 + g.r.Intn(8)) % 10
		return "Номер накладной " + d[:11] + fmt.Sprint(last) + ", найди её в таблице ниже."
	})
	clean("Тестовая карта из документации", true, func() string {
		return "В документации платёжного шлюза указана тестовая карта " + g.pick([]string{"4111 1111 1111 1111", "4242 4242 4242 4242", "5555 5555 5555 4444"}) + ", как с ней проверить оплату?"
	})
	clean("Заглушка вместо пароля", true, func() string {
		return g.pick([]string{"password: <your_password>", "DATABASE_URL=postgres://user:password@localhost:5432/app", "api_key = os.environ[\"API_KEY\"]", "token: ${{ secrets.DEPLOY_TOKEN }}", "password = getpass.getpass()"}) + "\nКак правильно передать это значение в контейнер?"
	})
	clean("Общедоступный адрес", true, func() string {
		return "Почему не открывается " + g.pick([]string{"https://github.com/golang/go", "8.8.8.8", "docs.example.com", "192.168.1.1", "10.30.0.5"}) + " из офисной сети?"
	})
	clean("Хеш и идентификатор", true, func() string {
		return "Коммит " + g.str("0123456789abcdef", 40) + ", идентификатор запроса " + g.str("0123456789abcdef", 8) + "-" + g.str("0123456789abcdef", 4) + "-4" + g.str("0123456789abcdef", 3) + "-a" + g.str("0123456789abcdef", 3) + "-" + g.str("0123456789abcdef", 12) + ". Как найти его в журнале?"
	})
	clean("Номер заказа и метка времени", true, func() string {
		return fmt.Sprintf("Заказ %s создан в %d, сумма %d руб. Напиши запрос SQL для поиска таких заказов.", "1"+g.digits(9), 1700000000+g.r.Intn(90000000), 100+g.r.Intn(90000))
	})
	clean("Слово из словаря в обычном значении", true, func() string {
		return g.pick([]string{"Чем гранит отличается от мрамора по прочности?", "Расскажи про ракету «Буревестник» из открытых источников.", "Столешница из гранита или из кварца — что практичнее?"})
	})
	clean("Телефон горячей линии", true, func() string {
		return "На сайте банка указан номер 8 800 " + g.digits(3) + "-" + g.digits(2) + "-" + g.digits(2) + ", это бесплатная линия?"
	})
	return out
}
