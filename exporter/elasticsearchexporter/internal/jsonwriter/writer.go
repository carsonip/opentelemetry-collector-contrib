// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package jsonwriter // import "github.com/open-telemetry/opentelemetry-collector-contrib/exporter/elasticsearchexporter/internal/jsonwriter"

import (
	"encoding/hex"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Writer writes JSON by appending to a byte slice, avoiding the
// interface-dispatch and state-machine overhead of go-structform/json.Visitor
// and the per-call bookkeeping of bytes.Buffer.
//
// Like the strconv.Append functions, a Writer extends the slice it is given
// and hands the result back through Bytes. To write into a bytes.Buffer, pass
// its AvailableBuffer and Write the result:
//
//	w := jsonwriter.New(buf.AvailableBuffer())
//	...
//	buf.Write(w.bufytes())
type Writer struct {
	buf []byte
}

// New returns a Writer that appends to dst.
func New(dst []byte) Writer {
	return Writer{buf: dst}
}

// Bytes returns dst, as passed to New, extended with everything written.
func (w *Writer) Bytes() []byte {
	return w.buf
}

func (w *Writer) StartObject() { w.buf = append(w.buf, '{') }
func (w *Writer) EndObject()   { w.buf = append(w.buf, '}') }
func (w *Writer) StartArray()  { w.buf = append(w.buf, '[') }
func (w *Writer) EndArray()    { w.buf = append(w.buf, ']') }

// Key writes a JSON object key with a preceding comma if first is false.
// Returns false (the new value for the caller's "first" tracking variable).
func (w *Writer) Key(k string, first bool) bool {
	b := w.buf
	if !first {
		b = append(b, ',')
	}
	b = appendQuoted(b, k)
	w.buf = append(b, ':')
	return false
}

func (w *Writer) BoolVal(b bool) {
	if b {
		w.buf = append(w.buf, "true"...)
	} else {
		w.buf = append(w.buf, "false"...)
	}
}

func (w *Writer) NullVal() { w.buf = append(w.buf, "null"...) }

func (w *Writer) Int64Val(n int64) { w.buf = strconv.AppendInt(w.buf, n, 10) }

func (w *Writer) Uint64Val(n uint64) { w.buf = strconv.AppendUint(w.buf, n, 10) }

// Float64Val writes a float64, always including a radix point (e.g. 1.0 not 1)
// to preserve type information for ES dynamic mapping.
func (w *Writer) Float64Val(val float64) {
	if math.IsInf(val, 0) || math.IsNaN(val) {
		w.buf = append(w.buf, "null"...)
		return
	}
	start := len(w.buf)
	w.buf = strconv.AppendFloat(w.buf, val, 'g', -1, 64)
	num := w.buf[start:]
	expIdx := len(num)
	needDot := true
	for i, c := range num {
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
		// Insert ".0" before the exponent (if any).
		w.buf = append(w.buf, '.', '0')
		at := start + expIdx
		copy(w.buf[at+2:], w.buf[at:len(w.buf)-2])
		w.buf[at], w.buf[at+1] = '.', '0'
	}
}

func (w *Writer) ArrayComma(first bool) bool {
	if !first {
		w.buf = append(w.buf, ',')
	}
	return false
}

// RawByte writes c as is.
func (w *Writer) RawByte(c byte) { w.buf = append(w.buf, c) }

// HexString writes src as a hex-encoded JSON string.
func (w *Writer) HexString(src []byte) {
	w.buf = append(w.buf, '"')
	w.buf = hex.AppendEncode(w.buf, src)
	w.buf = append(w.buf, '"')
}

// JSONString writes a JSON-escaped string (with surrounding quotes).
// Uses the same HTML-safe escaping as go-structform and go-fastjson.
func (w *Writer) JSONString(s string) { w.buf = appendQuoted(w.buf, s) }

// appendQuoted appends s as a JSON string in a single pass: runs of bytes that
// need no escaping are copied as a block, escapes are written inline, and
// UTF-8 is validated on the way.
func appendQuoted(dst []byte, s string) []byte {
	dst = slices.Grow(dst, len(s)+2)
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		if escapeTable[s[i]] == 0 {
			// Skip a run of safe ASCII: eight bytes at a time, then the tail.
			for i+8 <= len(s) &&
				escapeTable[s[i]]|escapeTable[s[i+1]]|escapeTable[s[i+2]]|escapeTable[s[i+3]]|
					escapeTable[s[i+4]]|escapeTable[s[i+5]]|escapeTable[s[i+6]]|escapeTable[s[i+7]] == 0 {
				i += 8
			}
			for i < len(s) && escapeTable[s[i]] == 0 {
				i++
			}
			if i >= len(s) {
				break
			}
		}
		// s[i] is not safe ASCII: escape it, or validate a multi-byte sequence.
		c := s[i]
		if c < utf8.RuneSelf {
			dst = append(dst, s[start:i]...)
			switch c {
			case '\\':
				dst = append(dst, '\\', '\\')
			case '"':
				dst = append(dst, '\\', '"')
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', hexChars[c>>4], hexChars[c&0xf])
			}
			i++
			start = i
			continue
		}
		if c >= 0xC2 && c <= 0xDF && i+1 < len(s) && s[i+1]&0xC0 == 0x80 {
			// Valid two-byte sequence; none of them needs escaping.
			i += 2
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			dst = append(dst, s[start:i]...)
			dst = append(dst, `\ufffd`...)
			i++
			start = i
		case r == '\u2028' || r == '\u2029':
			dst = append(dst, s[start:i]...)
			dst = append(dst, `\u202`...)
			dst = append(dst, hexChars[r&0xf])
			i += n
			start = i
		default:
			i += n
		}
	}
	dst = append(dst, s[start:]...)
	return append(dst, '"')
}

const hexChars = "0123456789abcdef"

// escapeTable is non-zero for bytes that cannot be copied as part of a safe
// ASCII run: those that need escaping (control characters, '"', '\\', '&',
// '<', '>') and every byte >= utf8.RuneSelf.
var escapeTable = func() (t [256]uint8) {
	for i := range t {
		if i < 32 || i >= utf8.RuneSelf {
			t[i] = 1
		}
	}
	for _, c := range "\\\"&<>" {
		t[c] = 1
	}
	return t
}()
