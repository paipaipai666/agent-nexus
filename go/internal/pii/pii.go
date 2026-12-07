package pii

import (
	"regexp"
	"strings"
)

var (
	emailPattern = regexp.MustCompile(`([\w.-])[\w.-]+@([\w.-]+\.\w+)`)
	phonePattern = regexp.MustCompile(`\b(1[3-9]\d)\d{4}(\d{4})\b`)
	keyPattern   = regexp.MustCompile(`(sk-)[A-Za-z0-9]{32,}`)
	cardPattern  = regexp.MustCompile(`\b(\d{4})\d{7,11}(\d{4})\b`)
)

func Contains(text string) bool {
	return emailPattern.MatchString(text) || phonePattern.MatchString(text) ||
		keyPattern.MatchString(text) || cardPattern.MatchString(text)
}

func Mask(text string) string {
	if text == "" {
		return text
	}
	text = emailPattern.ReplaceAllStringFunc(text, func(match string) string {
		at := strings.LastIndex(match, "@")
		if at < 0 {
			return match
		}
		domain := match[at+1:]
		dot := strings.LastIndex(domain, ".")
		if dot < 0 {
			return match[:1] + "***@" + domain
		}
		masked := strings.Repeat("*", dot)
		return match[:1] + "***@" + masked + domain[dot:]
	})
	text = phonePattern.ReplaceAllString(text, "$1****$2")
	text = keyPattern.ReplaceAllStringFunc(text, func(match string) string {
		stars := len(match) - 3
		if stars > 8 {
			stars = 8
		}
		suffix := ""
		if len(match) > 11 {
			suffix = "..."
		}
		return "sk-" + strings.Repeat("*", stars) + suffix
	})
	text = cardPattern.ReplaceAllString(text, "$1****$2")
	return text
}
