package core

import (
	"strings"
)

// validateTemporalLiteral checks whether a temporal literal string (date, time, datetime, wtc) is valid.
// Returns false if the literal is syntactically or calendrically invalid.
func validateTemporalLiteral(tok Token) bool {
	switch tok.Kind {
	case TokenDateLiteral:
		return validateDate(tok.Text)
	case TokenTimeLiteral:
		return validateTime(tok.Text)
	case TokenDateTimeLiteral:
		return validateDateTime(tok.Text)
	case TokenWTCLiteral:
		return validateWTC(tok.Text)
	}
	return true
}

// validateDate validates YYYY-, YYYY-MM, or YYYY-MM-DD.
func validateDate(s string) bool {
	if len(s) == 5 && s[4] == '-' {
		y := parseDecDigits(s[0:4])
		return y >= 1 && y <= 9999
	}
	if len(s) == 7 && s[4] == '-' {
		y := parseDecDigits(s[0:4])
		m := parseDecDigits(s[5:7])
		return y >= 1 && y <= 9999 && m >= 1 && m <= 12
	}
	return validateFullDate(s)
}

func validateFullDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	y := parseDecDigits(s[0:4])
	m := parseDecDigits(s[5:7])
	d := parseDecDigits(s[8:10])
	if y < 0 || m < 0 || d < 0 {
		return false
	}
	return isValidDate(y, m, d)
}

// validateTime validates HH:MM?(:SS?(frac)?)?(tz)?
func validateTime(s string) bool {
	i := 0
	// HH
	if i+2 > len(s) {
		return false
	}
	h := parseDecDigits(s[i : i+2])
	if h < 0 || h > 23 {
		return false
	}
	i += 2
	if i >= len(s) || s[i] != ':' {
		// HH: minimal time (with trailing colon)
		return true
	}
	i++ // consume :
	// optional MM
	if i+2 <= len(s) && isDigit(s[i]) && isDigit(s[i+1]) {
		mn := parseDecDigits(s[i : i+2])
		if mn < 0 || mn > 59 {
			return false
		}
		i += 2
		// optional :SS
		if i < len(s) && s[i] == ':' && i+3 <= len(s) && isDigit(s[i+1]) && isDigit(s[i+2]) {
			ss := parseDecDigits(s[i+1 : i+3])
			if ss < 0 || ss > 60 {
				return false
			}
			i += 3
			// optional fractional
			if i < len(s) && s[i] == '.' {
				i++
				fractionStart := i
				for i < len(s) && isDigit(s[i]) {
					i++
				}
				if i == fractionStart {
					return false
				}
			}
		}
	}
	// optional timezone
	i = skipTimezone(s, i)
	return i == len(s)
}

// validateDateTime validates a year-, month-, or day-granularity date followed
// by T and a time tick.
func validateDateTime(s string) bool {
	tIdx := strings.IndexByte(s, 'T')
	if tIdx < 0 {
		return false
	}
	if !validateDate(s[:tIdx]) {
		return false
	}
	return validateTime(s[tIdx+1:])
}

// validateWTC validates a datetime tick followed by &context.
func validateWTC(s string) bool {
	ampIdx := strings.IndexByte(s, '&')
	if ampIdx < 0 {
		return false
	}
	datetimePart := s[:ampIdx]
	context := s[ampIdx+1:]
	if !isValidWTCReference(context) {
		return false
	}
	return validateDateTime(datetimePart)
}

func isValidWTCReference(ref string) bool {
	if ref == "" {
		return false
	}
	if strings.EqualFold(ref, "local") && ref != "local" {
		return false
	}
	if strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.Contains(ref, "//") {
		return false
	}
	segments := strings.Split(ref, "/")
	for _, seg := range segments {
		if seg == "" {
			return false
		}
		for _, ch := range seg {
			if !isWTCContextRune(ch) {
				return false
			}
		}
	}
	return true
}

func isWTCContextRune(ch rune) bool {
	return (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') ||
		ch == '_' || ch == '-' || ch == '+' || ch == '.'
}

func isValidDate(y, m, d int) bool {
	if y == 0 || y > 9999 {
		return false
	}
	if m < 1 || m > 12 {
		return false
	}
	maxDay := daysInMonth(y, m)
	return d >= 1 && d <= maxDay
}

func daysInMonth(y, m int) int {
	switch m {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isLeapYear(y) {
			return 29
		}
		return 28
	}
	return 0
}

func isLeapYear(y int) bool {
	return (y%4 == 0 && y%100 != 0) || y%400 == 0
}

func parseDecDigits(s string) int {
	v := 0
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return -1
		}
		v = v*10 + int(c-'0')
	}
	return v
}

func skipTimezone(s string, i int) int {
	if i >= len(s) {
		return i
	}
	if s[i] == 'Z' {
		return i + 1
	}
	if (s[i] == '+' || s[i] == '-') && i+6 <= len(s) {
		if isDigit(s[i+1]) && isDigit(s[i+2]) && s[i+3] == ':' &&
			isDigit(s[i+4]) && isDigit(s[i+5]) {
			hour := parseDecDigits(s[i+1 : i+3])
			minute := parseDecDigits(s[i+4 : i+6])
			if hour <= 23 && minute <= 59 {
				return i + 6
			}
		}
	}
	return i
}
