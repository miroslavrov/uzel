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
	domains   []*regexp.Regexp
	repos     []string
	codenames []string
	subnets   []netip.Prefix
	regexes   []*regexp.Regexp
}

var ipv4Re = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)

func compileDictionary(d Dictionary) (*dictionary, error) {
	c := &dictionary{}
	for _, v := range d.Domains {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		c.domains = append(c.domains, regexp.MustCompile(`(?i)(?:^|[^a-z0-9.-])((?:[a-z0-9-]+\.)*`+regexp.QuoteMeta(v)+`)(?:$|[^a-z0-9-])`))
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
	for _, re := range c.domains {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			add("internal_domain", m[2], m[3])
		}
	}
	if len(c.repos) > 0 || len(c.codenames) > 0 {
		// ToLower может менять длину строки в байтах только для редких символов;
		// для них границы берутся по исходной строке без понижения регистра.
		low := strings.ToLower(text)
		if len(low) != len(text) {
			low = text
		}
		for _, r := range c.repos {
			for _, i := range indexAll(low, r) {
				add("internal_repo", i, i+len(r))
			}
		}
		for _, w := range c.codenames {
			for _, i := range indexAll(low, w) {
				if wordBounded(low, i, i+len(w)) {
					add("codename", i, i+len(w))
				}
			}
		}
	}
	if len(c.subnets) > 0 {
		for _, m := range ipv4Re.FindAllStringIndex(text, -1) {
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
