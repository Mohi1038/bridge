package main

import (
	"strings"
	"unicode"
)

func safeToastText(value string) string {
	safe := strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return ' '
		}
		return char
	}, value)
	safe = strings.ReplaceAll(safe, "`", "``")
	safe = strings.ReplaceAll(safe, "$", "`$")
	return strings.ReplaceAll(safe, "]]>", "")
}
