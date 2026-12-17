// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package jsonwriter // import "github.com/open-telemetry/opentelemetry-collector-contrib/exporter/elasticsearchexporter/internal/jsonwriter"

import (
	"bytes"
	"math"
	"strconv"
	"unicode/utf8"
)

// Writer writes JSON directly to a bytes.Buffer, avoiding the
// interface-dispatch and state-machine overhead of go-structform/json.Visitor.
type Writer struct {
	Buf *bytes.Buffer
}

func New(buf *bytes.Buffer) *Writer {
	return &Writer{Buf: buf}
}

func (w *Writer) StartObject() {
	w.Buf.WriteByte('{')
}

func (w *Writer) EndObject() {
	w.Buf.WriteByte('}')
}

func (w *Writer) StartArray() {
	w.Buf.WriteByte('[')
}

func (w *Writer) EndArray() {
	w.Buf.WriteByte(']')
}

// Key writes a JSON object key with a preceding comma if first is false.
// Returns false (the new value for the caller's "first" tracking variable).
func (w *Writer) Key(k string, first bool) bool {
	if safeASCII(k) {
		// Common case: write [,]"key": with a single buffer write.
		w.Buf.Grow(len(k) + 4)
		b := w.Buf.AvailableBuffer()
		if !first {
			b = append(b, ',')
		}
		b = append(b, '"')
		b = append(b, k...)
		b = append(b, '"', ':')
		w.Buf.Write(b)
		return false
	}
	if !first {
		w.Buf.WriteByte(',')
	}
	w.jsonStringSlow(k)
	w.Buf.WriteByte(':')
	return false
}

func (w *Writer) BoolVal(b bool) {
	if b {
		w.Buf.WriteString("true")
	} else {
		w.Buf.WriteString("false")
	}
}

func (w *Writer) NullVal() {
	w.Buf.WriteString("null")
}

func (w *Writer) Int64Val(n int64) {
	b := strconv.AppendInt(w.Buf.AvailableBuffer(), n, 10)
	w.Buf.Write(b)
}

func (w *Writer) Uint64Val(n uint64) {
	b := strconv.AppendUint(w.Buf.AvailableBuffer(), n, 10)
	w.Buf.Write(b)
}

// Float64Val writes a float64, always including a radix point (e.g. 1.0 not 1)
// to preserve type information for ES dynamic mapping.
func (w *Writer) Float64Val(val float64) {
	if math.IsInf(val, 0) || math.IsNaN(val) {
		w.Buf.WriteString("null")
		return
	}
	b := strconv.AppendFloat(w.Buf.AvailableBuffer(), val, 'g', -1, 64)
	needDot := true
	expIdx := len(b)
	for i, c := range b {
		if c == 'e' {
			expIdx = i
			break
		}
		if c == '.' {
			needDot = false
			break
		}
	}
	if needDot {
		// Insert ".0" before exponent.
		// Copy tail for reuse below. Any write to buf would overwrite the
		// remaining b content, leading to a corruption in the tail part.
		// tail length is based on IEEE 754 max exponent of +308 or min exponent of -324, padded
		// for alignment.
		var tail [8]byte
		n := copy(tail[:], b[expIdx:])
		w.Buf.Write(b[:expIdx])
		w.Buf.WriteString(".0")
		w.Buf.Write(tail[:n])
	} else {
		w.Buf.Write(b)
	}
}

func (w *Writer) ArrayComma(first bool) bool {
	if !first {
		w.Buf.WriteByte(',')
	}
	return false
}

// JSONString writes a JSON-escaped string (with surrounding quotes).
// Uses the same HTML-safe escaping as go-structform and go-fastjson.
func (w *Writer) JSONString(s string) {
	if safeASCII(s) {
		// Common case: nothing to escape. Write quote, contents and quote
		// with a single buffer write.
		w.Buf.Grow(len(s) + 2)
		b := append(w.Buf.AvailableBuffer(), '"')
		b = append(b, s...)
		b = append(b, '"')
		w.Buf.Write(b)
		return
	}
	w.jsonStringSlow(s)
}

// safeASCII reports whether s consists only of ASCII bytes that need no
// escaping. The scan is unrolled over a [256]uint8 table so that lookups by
// byte need no bounds check, and non-ASCII bytes are rejected the same way.
func safeASCII(s string) bool {
	for len(s) >= 8 {
		if escapeTable[s[0]]|escapeTable[s[1]]|escapeTable[s[2]]|escapeTable[s[3]]|
			escapeTable[s[4]]|escapeTable[s[5]]|escapeTable[s[6]]|escapeTable[s[7]] != 0 {
			return false
		}
		s = s[8:]
	}
	for i := 0; i < len(s); i++ {
		if escapeTable[s[i]] != 0 {
			return false
		}
	}
	return true
}

// jsonStringSlow writes a JSON-escaped string that safeASCII rejected. The
// output is built in the buffer's spare capacity and written once. Most
// escapes add a single byte, so twice the input length is reserved up front;
// append still handles anything longer.
func (w *Writer) jsonStringSlow(s string) {
	w.Buf.Grow(2*len(s) + 2)
	b := append(w.Buf.AvailableBuffer(), '"')
	p := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if escapeTable[c] == 0 {
				i++
				continue
			}
			b = append(b, s[p:i]...)
			switch c {
			case '\\':
				b = append(b, '\\', '\\')
			case '"':
				b = append(b, '\\', '"')
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				b = append(b, '\\', 'u', '0', '0', hexChars[c>>4], hexChars[c&0xf])
			}
			i++
			p = i
			continue
		}
		runeValue, runeWidth := utf8.DecodeRuneInString(s[i:])
		if runeValue == utf8.RuneError && runeWidth == 1 {
			b = append(b, s[p:i]...)
			b = append(b, `\ufffd`...)
			i++
			p = i
			continue
		}
		if runeValue == '\u2028' || runeValue == '\u2029' {
			b = append(b, s[p:i]...)
			b = append(b, `\u202`...)
			b = append(b, hexChars[runeValue&0xf])
			i += runeWidth
			p = i
			continue
		}
		i += runeWidth
	}
	b = append(b, s[p:]...)
	b = append(b, '"')
	w.Buf.Write(b)
}

const hexChars = "0123456789abcdef"

// escapeTable is non-zero for bytes that need escaping or are not ASCII
// (those take the slow path): control characters, '"', '\\', '&', '<', '>'
// and every byte >= utf8.RuneSelf.
var escapeTable [256]uint8

func init() {
	for i := range escapeTable {
		if i < 32 || i >= utf8.RuneSelf {
			escapeTable[i] = 1
		}
	}
	for _, c := range "\\\"&<>" {
		escapeTable[c] = 1
	}
}
