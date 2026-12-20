package rules

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

func isBase64(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '+' || b == '/' || b == '_' || b == '-'
}

func isHex(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
}

// base64Spans находит последовательности не короче 24 символов алфавита Base64
// вместе с завершающими знаками «=».
func base64Spans(text string) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); i++ {
		if !isBase64(text[i]) {
			continue
		}
		j := i
		for j < len(text) && isBase64(text[j]) {
			j++
		}
		if j-i >= 24 {
			end := j
			for end < len(text) && end < j+2 && text[end] == '=' {
				end++
			}
			out = append(out, [2]int{i, end})
		}
		i = j
	}
	return out
}

// hexSpans находит отдельно стоящие шестнадцатеричные последовательности
// чётной длины не короче 32 символов.
func hexSpans(text string) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); i++ {
		if !isWord(text[i]) {
			continue
		}
		j, hex := i, true
		for j < len(text) && isWord(text[j]) {
			hex = hex && isHex(text[j])
			j++
		}
		if hex && j-i >= 32 && (j-i)%2 == 0 {
			out = append(out, [2]int{i, j})
		}
		i = j
	}
	return out
}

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
	for _, m := range base64Spans(text) {
		s := strings.TrimRight(text[m[0]:m[1]], "=")
		enc := base64.RawStdEncoding
		if strings.ContainsAny(s, "-_") {
			enc = base64.RawURLEncoding
		}
		if raw, err := enc.DecodeString(s); err == nil {
			check(m[0], m[1], raw)
		}
	}
	for _, m := range hexSpans(text) {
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
