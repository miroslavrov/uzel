package rules

import (
	"math"
	"regexp"
	"strings"
	"unicode"
)

type pattern struct {
	rule string
	re   *regexp.Regexp
}

var secretPatterns = []pattern{
	{"private_key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"anthropic_key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{"openai_key", regexp.MustCompile(`\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{20,}`)},
	{"github_token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})`)},
	{"gitlab_token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"aws_access_key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"slack_token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"google_api_key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
	{"telegram_bot_token", regexp.MustCompile(`\b\d{8,10}:AA[A-Za-z0-9_-]{33}`)},
	{"yandex_oauth_token", regexp.MustCompile(`\by[0-3]_[A-Za-z0-9_-]{30,}`)},
	{"yandex_iam_token", regexp.MustCompile(`\bt1\.[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{20,}`)},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
}

var (
	urlCredsRe = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]+:([^\s@/]{3,})@[^\s/]+`)
	keywordRe  = regexp.MustCompile(`(?i)(?:пароль|password|passwd|pwd|secret|секрет|token|токен|api[_-]?key|access[_-]?key|private[_-]?key)["']?\s*(?:=>|:=|[:=])\s*["']?([^\s"',;]{8,})`)
	identChain = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
)

func scanSecrets(text string) []Finding {
	var out []Finding
	for _, p := range secretPatterns {
		for _, m := range p.re.FindAllStringIndex(text, -1) {
			out = append(out, Finding{Class: ClassSecret, Rule: p.rule, Start: m[0], End: m[1]})
		}
	}
	for _, m := range urlCredsRe.FindAllStringSubmatchIndex(text, -1) {
		if isPlaceholder(text[m[2]:m[3]]) {
			continue
		}
		out = append(out, Finding{Class: ClassSecret, Rule: "url_credentials", Start: m[0], End: m[1]})
	}
	for _, m := range keywordRe.FindAllStringSubmatchIndex(text, -1) {
		v := text[m[2]:m[3]]
		if !looksLikeSecretValue(v) {
			continue
		}
		out = append(out, Finding{Class: ClassSecret, Rule: "keyword_secret", Start: m[2], End: m[3]})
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
	return kinds >= 2 && entropy(v) >= 3.0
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
