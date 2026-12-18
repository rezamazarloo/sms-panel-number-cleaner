package cleaner

import (
	"unicode"
	"unicode/utf8"
)

// parseRecord applies the original Iranian number rules to one line or cell.
// A record with unmatched digits contributes to invalid even if it also yields
// recoverable numbers. Do not emit anything until the text check has passed.
func parseRecord(raw []byte, emit func(uint64) error) (invalid bool, err error) {
	var local [64]byte
	digits := local[:0]
	for len(raw) != 0 {
		r, n := utf8.DecodeRune(raw)
		raw = raw[n:]
		switch {
		case '0' <= r && r <= '9':
			digits = append(digits, byte(r))
		case '۰' <= r && r <= '۹':
			digits = append(digits, byte(r-'۰')+'0')
		case '٠' <= r && r <= '٩':
			digits = append(digits, byte(r-'٠')+'0')
		case r == utf8.RuneError && n == 1:
			return true, nil
		case unicode.IsSpace(r), unicode.IsPunct(r), unicode.IsSymbol(r):
		default:
			return true, nil
		}
	}
	if len(digits) < 10 {
		return true, nil
	}
	if candidate(digits) {
		return false, emit(national(digits))
	}

	// Maximize covered digits, then the number of matches, then prefer
	// earlier/longer matches. Only the next 14 scores can affect a choice.
	type score struct{ covered, matches int }
	var scores [15]score
	choices := make([]byte, len(digits))
	for i := len(digits) - 1; i >= 0; i-- {
		best := scores[(i+1)%len(scores)]
		for _, size := range [...]int{14, 12, 11, 10} {
			if i+size > len(digits) || !candidate(digits[i:i+size]) {
				continue
			}
			next := scores[(i+size)%len(scores)]
			next.covered += size
			next.matches++
			if next.covered > best.covered ||
				(next.covered == best.covered && next.matches > best.matches) ||
				(next == best && choices[i] == 0) {
				best, choices[i] = next, byte(size)
			}
		}
		scores[i%len(scores)] = best
	}
	for i := 0; i < len(digits); {
		size := int(choices[i])
		if size == 0 {
			invalid = true
			i++
			continue
		}
		if err := emit(national(digits[i : i+size])); err != nil {
			return false, err
		}
		i += size
	}
	return invalid, nil
}

func candidate(d []byte) bool {
	switch len(d) {
	case 10:
		return d[0] != '0'
	case 11:
		return d[0] == '0' && d[1] != '0'
	case 12:
		return d[0] == '9' && d[1] == '8' && d[2] != '0'
	case 14:
		return d[0] == '0' && d[1] == '0' && d[2] == '9' && d[3] == '8' && d[4] != '0'
	default:
		return false
	}
}

// A mobile's ten national digits start with 9.
func isMobile(key uint64) bool {
	return key >= 9_000_000_000
}

// A canonical key stores the ten significant digits. Restore the trunk
// prefix only when serializing, so numbers remain strings in JSON.
func national(d []byte) uint64 {
	var value uint64
	for _, b := range d[len(d)-10:] {
		value = value*10 + uint64(b-'0')
	}
	return value
}
