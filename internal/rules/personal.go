package rules

import (
	"regexp"
	"strings"
)

var (
	digits12Re  = regexp.MustCompile(`\d{12}`)
	digits10Re  = regexp.MustCompile(`\d{10}`)
	digits11Re  = regexp.MustCompile(`\d{11}`)
	digits20Re  = regexp.MustCompile(`\d{20}`)
	snilsRe     = regexp.MustCompile(`\d{3}-\d{3}-\d{3}[ -]\d{2}`)
	cardRe      = regexp.MustCompile(`\d{4}[ -]?\d{4}[ -]?\d{4}[ -]?\d{4}`)
	passportRe  = regexp.MustCompile(`\d{2} ?\d{2} ?(?:№ ?|N ?)?\d{6}`)
	phoneRe     = regexp.MustCompile(`(?:\+7|8)[ \-(]{0,2}\d{3}[ \-)]{0,2}\d{3}[ -]?\d{2}[ -]?\d{2}`)
	bikRe       = regexp.MustCompile(`04\d{7}`)
	notDigitsRe = regexp.MustCompile(`\D`)
)

// Общеизвестные тестовые номера карт платёжных систем: не персональные данные.
var testCards = map[string]bool{
	"4111111111111111": true, "4242424242424242": true, "4000000000000002": true,
	"4012888888881881": true, "5555555555554444": true, "5105105105105100": true,
	"2200000000000004": true, "2200000000000053": true, "4000000000000000": true,
}

func scanPersonal(text string) []Finding {
	var out []Finding
	add := func(rule string, s, e int) {
		out = append(out, Finding{Class: ClassPersonal, Rule: rule, Start: s, End: e})
	}

	for _, m := range snilsRe.FindAllStringIndex(text, -1) {
		if bounded(text, m[0], m[1]) && validSNILS(onlyDigits(text[m[0]:m[1]])) {
			add("snils", m[0], m[1])
		}
	}
	for _, m := range digits11Re.FindAllStringIndex(text, -1) {
		if bounded(text, m[0], m[1]) && validSNILS(text[m[0]:m[1]]) && hasContext(text, m[0], "снилс", "snils") {
			add("snils", m[0], m[1])
		}
	}
	for _, m := range digits12Re.FindAllStringIndex(text, -1) {
		if bounded(text, m[0], m[1]) && validINN12(text[m[0]:m[1]]) {
			add("inn", m[0], m[1])
		}
	}
	for _, m := range digits10Re.FindAllStringIndex(text, -1) {
		if bounded(text, m[0], m[1]) && validINN10(text[m[0]:m[1]]) && hasContext(text, m[0], "инн", "inn") {
			add("inn", m[0], m[1])
		}
	}
	for _, m := range cardRe.FindAllStringIndex(text, -1) {
		if !bounded(text, m[0], m[1]) {
			continue
		}
		d := onlyDigits(text[m[0]:m[1]])
		if validCard(d) {
			add("card", m[0], m[1])
		}
	}
	for _, m := range digits20Re.FindAllStringIndex(text, -1) {
		if !bounded(text, m[0], m[1]) {
			continue
		}
		acc := text[m[0]:m[1]]
		if hasContext(text, m[0], "счёт", "счет", "р/с", "к/с", "account") || accountMatchesBIK(text, acc) {
			add("account", m[0], m[1])
		}
	}
	for _, m := range passportRe.FindAllStringIndex(text, -1) {
		if bounded(text, m[0], m[1]) && hasContext(text, m[0], "паспорт", "серия", "passport") {
			add("passport", m[0], m[1])
		}
	}
	for _, m := range phoneRe.FindAllStringIndex(text, -1) {
		if !bounded(text, m[0], m[1]) {
			continue
		}
		s := text[m[0]:m[1]]
		if strings.HasPrefix(s, "+7") || len(onlyDigits(s)) != len(s) || hasContext(text, m[0], "тел", "моб", "phone", "номер") {
			add("phone", m[0], m[1])
		}
	}
	return out
}

func onlyDigits(s string) string { return notDigitsRe.ReplaceAllString(s, "") }

// bounded проверяет, что совпадение не является частью более длинного числа.
func bounded(text string, s, e int) bool {
	if s > 0 && isDigit(text[s-1]) {
		return false
	}
	if e < len(text) && isDigit(text[e]) {
		return false
	}
	return true
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// hasContext ищет ключевые слова в 48 байтах перед совпадением.
func hasContext(text string, pos int, words ...string) bool {
	from := pos - 48
	if from < 0 {
		from = 0
	}
	w := strings.ToLower(strings.ToValidUTF8(text[from:pos], ""))
	for _, k := range words {
		if strings.Contains(w, k) {
			return true
		}
	}
	return false
}

func weighted(d string, weights []int) int {
	sum := 0
	for i, w := range weights {
		sum += int(d[i]-'0') * w
	}
	return sum
}

func validINN10(d string) bool {
	if len(d) != 10 || allSame(d) {
		return false
	}
	c := weighted(d, []int{2, 4, 10, 3, 5, 9, 4, 6, 8}) % 11 % 10
	return c == int(d[9]-'0')
}

func validINN12(d string) bool {
	if len(d) != 12 || allSame(d) {
		return false
	}
	c1 := weighted(d, []int{7, 2, 4, 10, 3, 5, 9, 4, 6, 8}) % 11 % 10
	c2 := weighted(d, []int{3, 7, 2, 4, 10, 3, 5, 9, 4, 6, 8}) % 11 % 10
	return c1 == int(d[10]-'0') && c2 == int(d[11]-'0')
}

func validSNILS(d string) bool {
	if len(d) != 11 || allSame(d) {
		return false
	}
	sum := 0
	for i := 0; i < 9; i++ {
		sum += int(d[i]-'0') * (9 - i)
	}
	c := sum % 101
	if c == 100 {
		c = 0
	}
	return c == int(d[9]-'0')*10+int(d[10]-'0')
}

func validCard(d string) bool {
	if len(d) != 16 || allSame(d) || testCards[d] {
		return false
	}
	if d[0] < '2' || d[0] > '6' {
		return false
	}
	return luhn(d)
}

func luhn(d string) bool {
	sum := 0
	double := false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if double {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		double = !double
	}
	return sum%10 == 0
}

// accountMatchesBIK проверяет контрольный ключ расчётного счёта по БИК,
// найденному в том же тексте.
func accountMatchesBIK(text, acc string) bool {
	for _, m := range bikRe.FindAllStringIndex(text, -1) {
		if !bounded(text, m[0], m[1]) {
			continue
		}
		bik := text[m[0]:m[1]]
		full := bik[6:9] + acc
		w := []int{7, 1, 3}
		sum := 0
		for i := 0; i < len(full); i++ {
			sum += int(full[i]-'0') * w[i%3] % 10
		}
		if sum%10 == 0 {
			return true
		}
	}
	return false
}

func allSame(d string) bool {
	for i := 1; i < len(d); i++ {
		if d[i] != d[0] {
			return false
		}
	}
	return true
}
