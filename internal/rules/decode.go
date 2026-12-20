package rules

import (
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	base64Re = regexp.MustCompile(`[A-Za-z0-9+/_-]{24,}={0,2}`)
	hexRe    = regexp.MustCompile(`\b(?:[0-9a-fA-F]{2}){16,}\b`)
)

// scanDecoded декодирует фрагменты в Base64 и шестнадцатеричной записи и
// проверяет результат теми же правилами. Вложенное кодирование не раскрывается.
func (e *Engine) scanDecoded(text string) []Finding {
	var out []Finding
	check := func(start, end int, raw []byte) {
		if !mostlyText(raw) {
			return
		}
		for _, f := range e.scanPlain(string(raw)) {
			out = append(out, Finding{Class: f.Class, Rule: f.Rule, Start: start, End: end, Decoded: true})
		}
	}
	for _, m := range base64Re.FindAllStringIndex(text, -1) {
		s := strings.TrimRight(text[m[0]:m[1]], "=")
		enc := base64.RawStdEncoding
		if strings.ContainsAny(s, "-_") {
			enc = base64.RawURLEncoding
		}
		if raw, err := enc.DecodeString(s); err == nil {
			check(m[0], m[1], raw)
		}
	}
	for _, m := range hexRe.FindAllStringIndex(text, -1) {
		if raw, err := hex.DecodeString(text[m[0]:m[1]]); err == nil {
			check(m[0], m[1], raw)
		}
	}
	return out
}

func mostlyText(b []byte) bool {
	if len(b) < 8 || !utf8.Valid(b) {
		return false
	}
	printable, total := 0, 0
	for _, r := range string(b) {
		total++
		if unicode.IsPrint(r) || r == '\n' || r == '\t' || r == '\r' {
			printable++
		}
	}
	return printable*100 >= total*90
}
