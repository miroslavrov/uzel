package rules

import (
	"math"
	"regexp"
	"strings"
	"unicode"
)

// pattern — правило для значений с известным началом. Регулярное выражение
// применяется не ко всему тексту, а только к окрестностям мест, где встретилась
// одна из строк lits: полный проход по тексту на каждое правило слишком дорог.
type pattern struct {
	rule string
	re   *regexp.Regexp
	lits []string
	// line — значение содержит пробелы, окрестность тянется до конца строки.
	line bool
}

var secretPatterns = []pattern{
	{rule: "private_key", re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`), lits: []string{"-----BEGIN"}, line: true},
	{rule: "anthropic_key", re: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), lits: []string{"sk-ant-"}},
	{rule: "openai_key", re: regexp.MustCompile(`\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{20,}`), lits: []string{"sk-"}},
	{rule: "github_token", re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})`), lits: []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}},
	{rule: "gitlab_token", re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), lits: []string{"glpat-"}},
	{rule: "aws_access_key", re: regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), lits: []string{"AKIA", "ASIA"}},
	{rule: "slack_token", re: regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), lits: []string{"xox"}},
	{rule: "google_api_key", re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`), lits: []string{"AIza"}},
	{rule: "telegram_bot_token", re: regexp.MustCompile(`\b\d{8,10}:AA[A-Za-z0-9_-]{33}`), lits: []string{":AA"}},
	{rule: "yandex_oauth_token", re: regexp.MustCompile(`\by[0-3]_[A-Za-z0-9_-]{30,}`), lits: []string{"y0_", "y1_", "y2_", "y3_"}},
	{rule: "yandex_iam_token", re: regexp.MustCompile(`\bt1\.[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{20,}`), lits: []string{"t1."}},
	{rule: "jwt", re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), lits: []string{"eyJ"}},
}

var (
	urlCredsRe = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]+:([^\s@/]{3,})@[^\s/]+`)
	keywordRe  = regexp.MustCompile(`(?i)(?:пароль|password|passwd|pwd|secret|секрет|token|токен|api[_-]?key|access[_-]?key|private[_-]?key)["']?\s*(?:=>|:=|[:=])\s*["']?([^\s"',;]{8,})`)
	identChain = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
	// начала ключевых слов keywordRe в нижнем регистре
	keywordStems = []string{"парол", "passw", "pwd", "secret", "секрет", "token", "токен", "key"}
)

func isSpace(b byte) bool { return b == ' ' || b == '\n' || b == '\t' || b == '\r' }

// windows возвращает окрестности вхождений строк lits в search. Окрестность
// начинается за back байт до вхождения и тянется на ahead байт после него,
// а затем до ближайшего пробельного символа (при line — до конца строки):
// значение без пробелов целиком попадает в окрестность.
func windows(search string, lits []string, back, ahead int, line bool) [][2]int {
	var out [][2]int
	for _, lit := range lits {
		covered := 0 // до этой позиции текст уже покрыт окрестностью этой строки
		for from := 0; ; {
			i := strings.Index(search[from:], lit)
			if i < 0 {
				break
			}
			i += from
			from = i + len(lit)
			if from+ahead <= covered {
				continue
			}
			start := max(0, i-back)
			end := min(len(search), from+ahead)
			for end < len(search) && !(search[end] == '\n' || !line && isSpace(search[end])) {
				end++
			}
			out = append(out, [2]int{start, end})
			covered = end
		}
	}
	return out
}

func scanSecrets(text string) []Finding {
	var out []Finding
	for _, p := range secretPatterns {
		for _, w := range windows(text, p.lits, 16, 0, p.line) {
			for _, m := range p.re.FindAllStringIndex(text[w[0]:w[1]], -1) {
				out = append(out, Finding{Class: ClassSecret, Rule: p.rule, Start: w[0] + m[0], End: w[0] + m[1]})
			}
		}
	}
	creds := func(base int, part string) {
		for _, m := range urlCredsRe.FindAllStringSubmatchIndex(part, -1) {
			if isPlaceholder(part[m[2]:m[3]]) {
				continue
			}
			out = append(out, Finding{Class: ClassSecret, Rule: "url_credentials", Start: base + m[0], End: base + m[1]})
		}
	}
	for _, w := range windows(text, []string{"://"}, 0, 0, false) {
		// Окрестность расширяется назад на схему адреса и символ перед ней.
		start := w[0]
		for start > 0 && (isWord(text[start-1]) && text[start-1] != '_' || strings.IndexByte("+.-", text[start-1]) >= 0) {
			start--
		}
		start = max(0, start-1)
		creds(start, text[start:w[1]])
	}
	keyword := func(base int, part string) {
		for _, m := range keywordRe.FindAllStringSubmatchIndex(part, -1) {
			v := part[m[2]:m[3]]
			if !looksLikeSecretValue(v) {
				continue
			}
			out = append(out, Finding{Class: ClassSecret, Rule: "keyword_secret", Start: base + m[2], End: base + m[3]})
		}
	}
	// Ключевые слова ищутся без учёта регистра. Если понижение регистра меняет
	// длину текста в байтах (редкие символы), текст проверяется целиком.
	if low := strings.ToLower(text); len(low) != len(text) {
		keyword(0, text)
	} else {
		// 16 байт до начала слова хватает на его первую часть (api_, private_),
		// 80 байт после — на остаток слова, разделитель и пробелы.
		for _, w := range windows(low, keywordStems, 16, 80, false) {
			keyword(w[0], text[w[0]:w[1]])
		}
	}
	return out
}

var placeholders = map[string]bool{
	"password": true, "passwd": true, "pass": true, "пароль": true, "secret": true,
	"user": true, "example": true, "changeme": true, "your_password": true, "token": true,
}

func isPlaceholder(v string) bool {
	l := strings.ToLower(v)
	if placeholders[l] {
		return true
	}
	if strings.ContainsAny(v, "<>{}$%") {
		return true
	}
	return strings.Trim(v, "*xX.") == ""
}

// looksLikeSecretValue отсекает имена переменных, вызовы функций и заглушки:
// значение должно смешивать не меньше двух видов символов и иметь заметную энтропию.
func looksLikeSecretValue(v string) bool {
	if isPlaceholder(v) || strings.ContainsAny(v, "()[]") {
		return false
	}
	var lower, upper, digit, other bool
	for _, r := range v {
		switch {
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		default:
			other = true
		}
	}
	if !digit && identChain.MatchString(v) {
		return false
	}
	kinds := 0
	for _, b := range []bool{lower, upper, digit, other} {
		if b {
			kinds++
		}
	}
	// Чем разнообразнее состав значения, тем ниже порог по энтропии.
	h := entropy(v)
	return kinds >= 3 && h >= 2.5 || kinds >= 2 && h >= 3.0
}

// entropy — энтропия Шеннона в битах на символ.
func entropy(s string) float64 {
	if s == "" {
		return 0
	}
	freq := map[rune]int{}
	n := 0
	for _, r := range s {
		freq[r]++
		n++
	}
	var h float64
	for _, c := range freq {
		p := float64(c) / float64(n)
		h -= p * math.Log2(p)
	}
	return h
}
