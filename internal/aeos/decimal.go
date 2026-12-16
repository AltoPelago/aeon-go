package aeos

import (
	"regexp"
	"strconv"
	"strings"
)

// SignedDecimal represents a big integer power or offset as (negative, digits).
type SignedDecimal struct {
	Negative bool
	Digits   string
}

// ExactDecimal represents an arbitrary-precision decimal number:
// Sign: -1, 0, or 1.
// Digits: significant digits without leading or trailing zeros.
// Order: power of 10 for the most significant digit position.
type ExactDecimal struct {
	Sign   int
	Digits string
	Order  SignedDecimal
}

var decimalRegex = regexp.MustCompile(`^([+-]?)(?:([0-9]+)(?:\.([0-9]+))?|\.([0-9]+))(?:[eE]([+-]?[0-9]+))?$`)

func ParseExactDecimal(raw string) *ExactDecimal {
	if len(raw) > 65_536 {
		return nil
	}
	return parseExactDecimal(raw)
}

func parseExactDecimal(raw string) *ExactDecimal {
	match := decimalRegex.FindStringSubmatch(raw)
	if match == nil {
		return nil
	}
	integer := match[2]
	fraction := match[3]
	if fraction == "" {
		fraction = match[4]
	}
	if len(integer) > 1 && integer[0] == '0' {
		return nil
	}
	combined := integer + fraction
	trimmed := strings.TrimLeft(combined, "0")
	if trimmed == "" {
		return &ExactDecimal{
			Sign:   0,
			Digits: "0",
			Order:  SignedDecimal{Negative: false, Digits: "0"},
		}
	}
	expStr := match[5]
	if expStr == "" {
		expStr = "0"
	}
	exp := parseSignedDecimal(expStr)
	if exp == nil {
		return nil
	}
	order := signedDecimalAddSmall(*exp, len(trimmed)-len(fraction))
	sign := 1
	if match[1] == "-" {
		sign = -1
	}
	return &ExactDecimal{
		Sign:   sign,
		Digits: trimmed,
		Order:  order,
	}
}

// CompareDecimalLiterals returns -1 if left < right, 0 if left == right, 1 if left > right, or 0, false on parse error.
func CompareDecimalLiterals(left, right string) (int, bool) {
	lv := ParseExactDecimal(left)
	rv := ParseExactDecimal(right)
	if lv == nil || rv == nil {
		return 0, false
	}
	if lv.Sign != rv.Sign {
		if lv.Sign < rv.Sign {
			return -1, true
		}
		return 1, true
	}
	if lv.Sign == 0 {
		return 0, true
	}
	cmp := compareSignedDecimal(lv.Order, rv.Order)
	if cmp == 0 {
		width := len(lv.Digits)
		if len(rv.Digits) > width {
			width = len(rv.Digits)
		}
		padL := lv.Digits + strings.Repeat("0", width-len(lv.Digits))
		padR := rv.Digits + strings.Repeat("0", width-len(rv.Digits))
		if padL < padR {
			cmp = -1
		} else if padL > padR {
			cmp = 1
		} else {
			cmp = 0
		}
	}
	if lv.Sign < 0 {
		return -cmp, true
	}
	return cmp, true
}

func parseSignedDecimal(value string) *SignedDecimal {
	negative := strings.HasPrefix(value, "-")
	unsigned := value
	if strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-") {
		unsigned = value[1:]
	}
	if unsigned == "" {
		return nil
	}
	for i := 0; i < len(unsigned); i++ {
		if unsigned[i] < '0' || unsigned[i] > '9' {
			return nil
		}
	}
	digits := strings.TrimLeft(unsigned, "0")
	if digits == "" {
		digits = "0"
	}
	return &SignedDecimal{
		Negative: negative && digits != "0",
		Digits:   digits,
	}
}

func signedDecimalAddSmall(val SignedDecimal, addition int) SignedDecimal {
	if addition == 0 {
		return val
	}
	addNeg := addition < 0
	addAbs := addition
	if addNeg {
		addAbs = -addAbs
	}
	addDigits := strconv.Itoa(addAbs)
	if val.Digits == "0" {
		return SignedDecimal{Negative: addNeg, Digits: addDigits}
	}
	if val.Negative == addNeg {
		return SignedDecimal{Negative: val.Negative, Digits: addUnsignedDecimal(val.Digits, addDigits)}
	}
	cmp := compareUnsignedDecimal(val.Digits, addDigits)
	if cmp == 0 {
		return SignedDecimal{Negative: false, Digits: "0"}
	}
	if cmp > 0 {
		return SignedDecimal{Negative: val.Negative, Digits: subtractUnsignedDecimal(val.Digits, addDigits)}
	}
	return SignedDecimal{Negative: addNeg, Digits: subtractUnsignedDecimal(addDigits, val.Digits)}
}

func compareSignedDecimal(left, right SignedDecimal) int {
	if left.Negative != right.Negative {
		if left.Negative {
			return -1
		}
		return 1
	}
	cmp := compareUnsignedDecimal(left.Digits, right.Digits)
	if left.Negative {
		return -cmp
	}
	return cmp
}

func compareUnsignedDecimal(left, right string) int {
	if len(left) != len(right) {
		if len(left) < len(right) {
			return -1
		}
		return 1
	}
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

func addUnsignedDecimal(left, right string) string {
	var out []byte
	carry := 0
	i := len(left) - 1
	j := len(right) - 1
	for i >= 0 || j >= 0 || carry > 0 {
		sum := carry
		if i >= 0 {
			sum += int(left[i] - '0')
			i--
		}
		if j >= 0 {
			sum += int(right[j] - '0')
			j--
		}
		out = append(out, byte(sum%10+'0'))
		carry = sum / 10
	}
	for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
		out[l], out[r] = out[r], out[l]
	}
	return string(out)
}

func subtractUnsignedDecimal(left, right string) string {
	var out []byte
	borrow := 0
	i := len(left) - 1
	j := len(right) - 1
	for i >= 0 {
		diff := int(left[i]-'0') - borrow
		if j >= 0 {
			diff -= int(right[j] - '0')
			j--
		}
		if diff < 0 {
			diff += 10
			borrow = 1
		} else {
			borrow = 0
		}
		out = append(out, byte(diff+'0'))
		i--
	}
	for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
		out[l], out[r] = out[r], out[l]
	}
	trimmed := strings.TrimLeft(string(out), "0")
	if trimmed == "" {
		return "0"
	}
	return trimmed
}

func CountIntegerDigits(raw string) int {
	text := raw
	if strings.HasPrefix(text, "+") || strings.HasPrefix(text, "-") {
		text = text[1:]
	}
	decIdx := strings.IndexByte(text, '.')
	eIdx := strings.IndexByte(text, 'e')
	EIdx := strings.IndexByte(text, 'E')
	end := len(text)
	if decIdx != -1 && decIdx < end {
		end = decIdx
	}
	if eIdx != -1 && eIdx < end {
		end = eIdx
	}
	if EIdx != -1 && EIdx < end {
		end = EIdx
	}
	count := 0
	for i := 0; i < end; i++ {
		if text[i] >= '0' && text[i] <= '9' {
			count++
		}
	}
	return count
}

func CountFormDigits(valueType string, raw string) int {
	if valueType == "NumberLiteral" || valueType == "IntegerLiteral" || valueType == "FloatLiteral" {
		return CountIntegerDigits(raw)
	}
	body := strings.TrimLeft(raw, "#%^")
	body = strings.TrimLeft(body, "+-")
	body = strings.ReplaceAll(body, "_", "")
	count := 0
	for _, ch := range body {
		if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '&' || ch == '!' {
			count++
		}
	}
	return count
}

func IsFormNegative(raw string) bool {
	return strings.HasPrefix(raw, "-") || (len(raw) > 1 && strings.ContainsRune("$#%^", rune(raw[0])) && raw[1] == '-')
}

func DeclaredRadixFromDatatype(datatype *string) *int {
	if datatype == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*datatype)
	lowered := strings.ToLower(trimmed)
	if lowered == "decimal" {
		val := 10
		return &val
	}
	aliases := map[string]int{"radix2": 2, "radix6": 6, "radix8": 8, "radix12": 12, "radix16": 16}
	if b, ok := aliases[lowered]; ok {
		return &b
	}
	rMatch := regexp.MustCompile(`(?i)^radix\[(\d+)\]$`).FindStringSubmatch(trimmed)
	if rMatch != nil {
		if b, err := strconv.Atoi(rMatch[1]); err == nil && b >= 2 && b <= 64 {
			return &b
		}
	}
	return nil
}

func FirstInvalidRadixDigit(raw string, radix int) (string, bool) {
	body := strings.TrimPrefix(raw, "%")
	body = strings.TrimLeft(body, "+-")
	body = strings.ReplaceAll(body, "_", "")
	for _, ch := range body {
		val, ok := RadixDigitValue(ch)
		if ok && val >= radix {
			return string(ch), true
		}
	}
	return "", false
}

func RadixDigitValue(ch rune) (int, bool) {
	if ch >= '0' && ch <= '9' {
		return int(ch - '0'), true
	}
	if ch >= 'a' && ch <= 'z' {
		return int(ch-'a') + 10, true
	}
	if ch >= 'A' && ch <= 'Z' {
		return int(ch-'A') + 10, true
	}
	if ch == '&' {
		return 36, true
	}
	if ch == '!' {
		return 37, true
	}
	return 0, false
}
