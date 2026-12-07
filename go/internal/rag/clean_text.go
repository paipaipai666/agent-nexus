package rag

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	controlChars   = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)
	extraNewlines  = regexp.MustCompile(`\n{3,}`)
	fullwidthTable = strings.NewReplacer(
		"０", "0", "１", "1", "２", "2", "３", "3", "４", "4",
		"５", "5", "６", "6", "７", "7", "８", "8", "９", "9",
		"Ａ", "A", "Ｂ", "B", "Ｃ", "C", "Ｄ", "D", "Ｅ", "E", "Ｆ", "F", "Ｇ", "G",
		"Ｈ", "H", "Ｉ", "I", "Ｊ", "J", "Ｋ", "K", "Ｌ", "L", "Ｍ", "M", "Ｎ", "N",
		"Ｏ", "O", "Ｐ", "P", "Ｑ", "Q", "Ｒ", "R", "Ｓ", "S", "Ｔ", "T", "Ｕ", "U",
		"Ｖ", "V", "Ｗ", "W", "Ｘ", "X", "Ｙ", "Y", "Ｚ", "Z",
		"ａ", "a", "ｂ", "b", "ｃ", "c", "ｄ", "d", "ｅ", "e", "ｆ", "f", "ｇ", "g",
		"ｈ", "h", "ｉ", "i", "ｊ", "j", "ｋ", "k", "ｌ", "l", "ｍ", "m", "ｎ", "n",
		"ｏ", "o", "ｐ", "p", "ｑ", "q", "ｒ", "r", "ｓ", "s", "ｔ", "t", "ｕ", "u",
		"ｖ", "v", "ｗ", "w", "ｘ", "x", "ｙ", "y", "ｚ", "z",
	)
)

func CleanText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = controlChars.ReplaceAllString(text, "")
	text = fullwidthTable.Replace(text)
	text = extraNewlines.ReplaceAllString(text, "\n\n")
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
			continue
		}
		if len([]rune(line)) >= 3 || containsWideContent(line) {
			lines = append(lines, line)
		}
	}
	text = strings.Join(lines, "\n")
	text = joinWideNewlines(text)
	return strings.TrimSpace(text)
}

func containsWideContent(line string) bool {
	for _, char := range line {
		if char > unicode.MaxASCII || unicode.IsPunct(char) {
			return true
		}
	}
	return false
}

func joinWideNewlines(text string) string {
	lines := strings.Split(text, "\n")
	out := []string{}
	for index, line := range lines {
		if index > 0 && line != "" && lines[index-1] != "" && !isASCII(lines[index-1]) && !isASCII(line) {
			out[len(out)-1] += line
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func isASCII(value string) bool {
	for _, char := range value {
		if char > unicode.MaxASCII {
			return false
		}
	}
	return true
}
