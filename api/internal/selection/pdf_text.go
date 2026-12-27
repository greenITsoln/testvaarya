package selection

import "unicode/utf16"

// PDFPlainText reads uncompressed PDF literal strings, including the UTF-16BE
// text go-pdf/fpdf writes for the bundled font.
func PDFPlainText(raw []byte) string {
	var out []rune
	for i := 0; i < len(raw); i++ {
		if raw[i] != '(' {
			continue
		}
		buf, next, ok := readPDFLiteral(raw, i+1)
		if !ok {
			continue
		}
		i = next
		out = append(out, decodePDFLiteral(buf)...)
		out = append(out, '\n')
	}
	return string(out)
}

func readPDFLiteral(raw []byte, start int) ([]byte, int, bool) {
	var buf []byte
	for j := start; j < len(raw); j++ {
		if raw[j] == '\\' && j+1 < len(raw) {
			switch raw[j+1] {
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			default:
				buf = append(buf, raw[j+1])
			}
			j++
			continue
		}
		if raw[j] == ')' {
			return buf, j, true
		}
		buf = append(buf, raw[j])
	}
	return nil, start, false
}

func decodePDFLiteral(buf []byte) []rune {
	start := 0
	if len(buf) >= 2 && buf[0] == 0xFE && buf[1] == 0xFF {
		start = 2
	} else if !utf16BE(buf) {
		return []rune(string(buf))
	}
	if (len(buf)-start)%2 == 1 {
		buf = buf[:len(buf)-1]
	}
	units := make([]uint16, 0, (len(buf)-start)/2)
	for i := start; i+1 < len(buf); i += 2 {
		units = append(units, uint16(buf[i])<<8|uint16(buf[i+1]))
	}
	return utf16.Decode(units)
}

func utf16BE(buf []byte) bool {
	if len(buf) < 4 || len(buf)%2 != 0 {
		return false
	}
	zeros := 0
	for i := 0; i < len(buf); i += 2 {
		if buf[i] == 0 {
			zeros++
		}
	}
	return zeros*2 >= len(buf)/2
}
