package rag

import "strings"

func stringsTrimSpace(value string) string { return strings.TrimSpace(value) }

func stringsReplaceAll(value, old, new string) string { return strings.ReplaceAll(value, old, new) }

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
