package rules

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Dictionary — словарь организации: всё, что считается внутренним.
type Dictionary struct {
	Domains   []string `json:"domains" yaml:"domains"`
	Repos     []string `json:"repos" yaml:"repos"`
	Subnets   []string `json:"subnets" yaml:"subnets"`
	Codenames []string `json:"codenames" yaml:"codenames"`
	Regexes   []string `json:"regexes" yaml:"regexes"`
}

type dictionary struct {
	domains []*regexp.Regexp
	// domainLits — первая часть каждого домена: по ней находятся места для проверки.
	domainLits []string
	repos      []string
	codenames  []string
	subnets    []netip.Prefix
	regexes    []*regexp.Regexp
}

func compileDictionary(d Dictionary) (*dictionary, error) {
	c := &dictionary{}
	for _, v := range d.Domains {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		// Точка может быть записана «обезвреженной»: [.], (.) или [dot].
		const dot = `(?:\.|\[\.\]|\(\.\)|\[dot\])`
		name := strings.ReplaceAll(regexp.QuoteMeta(v), `\.`, dot)
		c.domainLits = append(c.domainLits, strings.SplitN(v, ".", 2)[0])
		c.domains = append(c.domains, regexp.MustCompile(`(?i)(?:^|[^a-z0-9.-])((?:[a-z0-9-]+`+dot+`)*`+name+`)(?:$|[^a-z0-9-])`))
	}
	for _, v := range d.Repos {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			c.repos = append(c.repos, v)
		}
	}
	for _, v := range d.Codenames {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			c.codenames = append(c.codenames, v)
		}
	}
	for _, v := range d.Subnets {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		p, err := netip.ParsePrefix(v)
		if err != nil {
			return nil, fmt.Errorf("подсеть %q: %w", v, err)
		}
		c.subnets = append(c.subnets, p)
	}
	for _, v := range d.Regexes {
		if strings.TrimSpace(v) == "" {
			continue
		}
		re, err := regexp.Compile(v)
		if err != nil {
			return nil, fmt.Errorf("регулярное выражение %q: %w", v, err)
		}
		c.regexes = append(c.regexes, re)
	}
	return c, nil
}

func (c *dictionary) scan(text string) []Finding {
	if c == nil {
		return nil
	}
	var out []Finding
	add := func(rule string, s, e int) {
		out = append(out, Finding{Class: ClassInternal, Rule: rule, Start: s, End: e})
	}
	// Поиск идёт по тексту в нижнем регистре. ToLower может менять длину
	// строки в байтах только для редких символов; тогда границы берутся
	// по исходной строке, а домены ищутся по всему тексту.
	low := strings.ToLower(text)
	exact := len(low) == len(text)
	if !exact {
		low = text
	}
	for k, re := range c.domains {
		if !exact {
			for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
				add("internal_domain", m[2], m[3])
			}
			continue
		}
		// Имя узла не содержит пробелов: проверяется слово вокруг вхождения.
		covered := 0
		for _, i := range indexAll(low, c.domainLits[k]) {
			if i < covered {
				continue
			}
			start, end := i, i
			for start > 0 && !isSpace(low[start-1]) {
				start--
			}
			for end < len(low) && !isSpace(low[end]) {
				end++
			}
			// Символ перед словом нужен выражению как граница имени.
			from := max(0, start-1)
			for _, m := range re.FindAllStringSubmatchIndex(text[from:end], -1) {
				add("internal_domain", from+m[2], from+m[3])
			}
			covered = end
		}
	}
	if len(c.repos) > 0 || len(c.codenames) > 0 {
		for _, r := range c.repos {
			for _, i := range indexAll(low, r) {
				add("internal_repo", i, i+len(r))
			}
		}
		for _, w := range c.codenames {
			for _, i := range indexAll(low, w) {
				// Название может стоять в косвенном падеже: «Гранита», «Гранитом».
				if end := i + len(w) + caseEnding(low[i+len(w):]); wordBounded(low, i, end) {
					add("codename", i, end)
				}
			}
		}
	}
	if len(c.subnets) > 0 {
		for _, m := range ipv4Spans(text) {
			addr, err := netip.ParseAddr(text[m[0]:m[1]])
			if err != nil {
				continue
			}
			for _, p := range c.subnets {
				if p.Contains(addr) {
					add("internal_address", m[0], m[1])
					break
				}
			}
		}
	}
	for _, re := range c.regexes {
		for _, m := range re.FindAllStringIndex(text, -1) {
			if m[1] > m[0] {
				add("custom_regex", m[0], m[1])
			}
		}
	}
	return out
}

func indexAll(s, sub string) []int {
	var out []int
	for from := 0; ; {
		i := strings.Index(s[from:], sub)
		if i < 0 {
			return out
		}
		out = append(out, from+i)
		from += i + len(sub)
	}
}

func wordBounded(s string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	if end < len(s) {
		r, _ := utf8.DecodeRuneInString(s[end:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// caseEnding возвращает длину падежного окончания в начале s: до двух
// строчных русских букв, после которых слово заканчивается.
func caseEnding(s string) int {
	n := 0
	for k := 0; k < 3; k++ {
		r, size := utf8.DecodeRuneInString(s[n:])
		if r < 'а' || r > 'я' {
			return n
		}
		if k == 2 {
			return 0
		}
		n += size
	}
	return n
}

func isWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// ipv4Spans находит записи вида «a.b.c.d» из чисел длиной до трёх цифр,
// не примыкающие к буквам и цифрам.
func ipv4Spans(text string) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			continue
		}
		if i > 0 && isWord(text[i-1]) {
			continue
		}
		j, ok := i, true
		for part := 0; part < 4 && ok; part++ {
			n := 0
			for j < len(text) && text[j] >= '0' && text[j] <= '9' {
				j++
				n++
			}
			ok = n >= 1 && n <= 3
			if ok && part < 3 {
				if ok = j < len(text) && text[j] == '.'; ok {
					j++
				}
			}
		}
		if ok && (j == len(text) || !isWord(text[j])) {
			out = append(out, [2]int{i, j})
			i = j - 1
		}
	}
	return out
}
