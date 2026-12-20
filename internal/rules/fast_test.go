package rules

import (
	"math/rand"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Правила применяют регулярные выражения не ко всему тексту, а к окрестностям
// характерных мест. Эти проверки сравнивают ускоренный поиск с прямым проходом
// выражений по всему тексту на случайных текстах.

var (
	refIPv4   = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
	refBase64 = regexp.MustCompile(`[A-Za-z0-9+/_-]{24,}={0,2}`)
	refHex    = regexp.MustCompile(`\b(?:[0-9a-fA-F]{2}){16,}\b`)
)

var pieces = []string{
	" ", " ", " ", "\n", "\t", ", ", ". ", ": ", "=", "= ", ":", "\"", "'", "(", ")", "-", "+7", "8", "№ ", "N",
	"пароль", "Password", "TOKEN", "api_key", "secret", "токен", "private-key", "ключ", "ИНН", "снилс", "паспорт", "тел", "счёт", "БИК 044525225",
	"sk-", "sk-ant-", "ghp_", "glpat-", "AKIA", "xoxb-", "AIza", ":AA", "y0_", "t1.", "eyJ", "-----BEGIN ", "RSA PRIVATE KEY-----", "://", "postgres", "user:", "@host",
	"7707083893", "500100732259", "112-233-445 95", "4276 3800 1234 5679", "4276.3800.1234.5679", "40702810938000000001", "45 08 123456", "912 345-67-89", "800 555-35-35",
	"corp", ".corp.example.ru", "corp[.]example[.]ru", "CORP.EXAMPLE.RU", "jira.", "example.ru", "10.20.3.4", "10.20.", "256.1.1.1", "1.2.3", "Гранит", "гранита", "гранитный",
	"aGVsbG8gd29ybGQgaGVsbG8gd29ybGQ=", "R0lUSFVCX1RPS0VOPWdocF8", "deadbeefdeadbeefdeadbeefdeadbeef", "0123456789abcdef", "İ",
}

func randomText(r *rand.Rand) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"
	var b strings.Builder
	for n := 1 + r.Intn(40); n > 0; n-- {
		switch r.Intn(5) {
		case 0:
			for k := r.Intn(45); k > 0; k-- {
				b.WriteByte(alphabet[r.Intn(len(alphabet))])
			}
		case 1:
			for k := r.Intn(22); k > 0; k-- {
				b.WriteByte(byte('0' + r.Intn(10)))
			}
		default:
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
	}
	return b.String()
}

func spans(m [][]int) [][2]int {
	var out [][2]int
	for _, x := range m {
		out = append(out, [2]int{x[0], x[1]})
	}
	return out
}

func refSecrets(text string) []Finding {
	var out []Finding
	for _, p := range secretPatterns {
		for _, m := range p.re.FindAllStringIndex(text, -1) {
			out = append(out, Finding{Class: ClassSecret, Rule: p.rule, Start: m[0], End: m[1]})
		}
	}
	for _, m := range urlCredsRe.FindAllStringSubmatchIndex(text, -1) {
		if !isPlaceholder(text[m[2]:m[3]]) {
			out = append(out, Finding{Class: ClassSecret, Rule: "url_credentials", Start: m[0], End: m[1]})
		}
	}
	for _, m := range keywordRe.FindAllStringSubmatchIndex(text, -1) {
		if looksLikeSecretValue(text[m[2]:m[3]]) {
			out = append(out, Finding{Class: ClassSecret, Rule: "keyword_secret", Start: m[2], End: m[3]})
		}
	}
	return out
}

// set убирает повторы и вложенные срабатывания: ускоренный поиск может найти
// одно место дважды, если окрестности перекрываются.
func set(in []Finding) []Finding { return normalize(append([]Finding(nil), in...)) }

// covers сообщает, что каждое срабатывание из want лежит внутри срабатывания из got.
// Для секретов ускоренный поиск строже прямого прохода: прямой проход, найдя
// ключевое слово с неподходящим значением, пропускает слова внутри этого значения,
// а ускоренный проверяет каждое.
func covers(got, want []Finding) bool {
	for _, w := range want {
		ok := false
		for _, g := range got {
			ok = ok || g.Class == w.Class && g.Start <= w.Start && w.End <= g.End
		}
		if !ok {
			return false
		}
	}
	return true
}

func TestFastScanMatchesFullScan(t *testing.T) {
	c, err := compileDictionary(Dictionary{Domains: []string{"corp.example.ru"}})
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 8000; i++ {
		text := randomText(r)
		if got, want := ipv4Spans(text), spans(refIPv4.FindAllStringIndex(text, -1)); !reflect.DeepEqual(got, want) {
			t.Fatalf("адреса: %v и %v в %q", got, want, text)
		}
		if got, want := base64Spans(text), spans(refBase64.FindAllStringIndex(text, -1)); !reflect.DeepEqual(got, want) {
			t.Fatalf("Base64: %v и %v в %q", got, want, text)
		}
		if got, want := hexSpans(text), spans(refHex.FindAllStringIndex(text, -1)); !reflect.DeepEqual(got, want) {
			t.Fatalf("шестнадцатеричная запись: %v и %v в %q", got, want, text)
		}
		if got, want := scanSecrets(text), refSecrets(text); !covers(got, want) {
			t.Fatalf("секреты: %v и %v в %q", got, want, text)
		}
		if got, want := set(scanPersonal(text)), set(scanPersonalIn(text, [][2]int{{0, len(text)}})); !reflect.DeepEqual(got, want) {
			t.Fatalf("персональные данные: %v и %v в %q", got, want, text)
		}
		var want []Finding
		for _, m := range c.domains[0].FindAllStringSubmatchIndex(text, -1) {
			want = append(want, Finding{Class: ClassInternal, Rule: "internal_domain", Start: m[2], End: m[3]})
		}
		// Прямой проход пропускает домен, стоящий сразу после другого: разделяющий
		// их пробел уже отнесён к первому совпадению. Ускоренный поиск находит оба.
		if got := c.scan(text); !covers(got, want) {
			t.Fatalf("домены: %v и %v в %q", got, want, text)
		}
	}
}
