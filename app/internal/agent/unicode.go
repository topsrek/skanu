package agent

import (
	"strings"
	"unicode"
	"unicode/utf16"
)

// unescapeLiteralUnicode turns accidental literal \uXXXX sequences into UTF-8.
// Models sometimes emit H\u00e4ndler or the JSON form H\\u00e4ndler instead of Händler.
// Surrogate pairs become one rune. A lone surrogate becomes the replacement character.
func unescapeLiteralUnicode(s string) string {
	if !strings.Contains(s, `\u`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		cp, n, ok := parseUEscape(s, i)
		if !ok {
			b.WriteByte(s[i])
			i++
			continue
		}
		if utf16.IsSurrogate(cp) {
			if cp2, n2, ok2 := parseUEscape(s, i+n); ok2 {
				if r := utf16.DecodeRune(cp, cp2); r != unicode.ReplacementChar {
					b.WriteRune(r)
					i += n + n2
					continue
				}
			}
			b.WriteRune(unicode.ReplacementChar)
			i += n
			continue
		}
		b.WriteRune(cp)
		i += n
	}
	return b.String()
}

// parseUEscape reads \\uXXXX (8 bytes) or \uXXXX (6 bytes) at i.
func parseUEscape(s string, i int) (rune, int, bool) {
	if i >= len(s) || s[i] != '\\' {
		return 0, 0, false
	}
	if i+6 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' && isHex4(s[i+3:i+7]) {
		return hexRune(s[i+3 : i+7]), 7, true
	}
	if i+5 < len(s) && s[i+1] == 'u' && isHex4(s[i+2:i+6]) {
		return hexRune(s[i+2 : i+6]), 6, true
	}
	return 0, 0, false
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func hexRune(s string) rune {
	var n rune
	for i := 0; i < 4; i++ {
		n <<= 4
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			n += rune(c - '0')
		case c >= 'a' && c <= 'f':
			n += rune(c-'a') + 10
		default:
			n += rune(c-'A') + 10
		}
	}
	return n
}
