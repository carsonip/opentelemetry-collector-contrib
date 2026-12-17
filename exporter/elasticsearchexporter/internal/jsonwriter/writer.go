// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package jsonwriter // import "github.com/open-telemetry/opentelemetry-collector-contrib/exporter/elasticsearchexporter/internal/jsonwriter"

import (
	"bytes"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Writer writes JSON by appending to a byte slice, avoiding the
// interface-dispatch and state-machine overhead of go-structform/json.Visitor
// and the per-call bookkeeping of bytes.Buffer.
//
// The slice starts in the spare capacity of the bytes.Buffer passed to New.
// Flush must be called once the document is complete to commit it to the
// buffer; the buffer must not be used in between.
type Writer struct {
	// B holds the document written so far. It is exposed so that callers can
	// append values (for example strconv.AppendUint) directly.
	B   []byte
	buf *bytes.Buffer
}

func New(buf *bytes.Buffer) *Writer {
	return &Writer{B: buf.AvailableBuffer(), buf: buf}
}

// Flush commits the written document to the underlying buffer.
func (w *Writer) Flush() {
	w.buf.Write(w.B)
	w.B = w.buf.AvailableBuffer()
}

func (w *Writer) StartObject() { w.B = append(w.B, '{') }
func (w *Writer) EndObject()   { w.B = append(w.B, '}') }
func (w *Writer) StartArray()  { w.B = append(w.B, '[') }
func (w *Writer) EndArray()    { w.B = append(w.B, ']') }

// Key writes a JSON object key with a preceding comma if first is false.
// Returns false (the new value for the caller's "first" tracking variable).
func (w *Writer) Key(k string, first bool) bool {
	b := w.B
	if !first {
		b = append(b, ',')
	}
	b = appendQuoted(b, k)
	w.B = append(b, ':')
	return false
}

func (w *Writer) BoolVal(b bool) {
	if b {
		w.B = append(w.B, "true"...)
	} else {
		w.B = append(w.B, "false"...)
	}
}

func (w *Writer) NullVal() { w.B = append(w.B, "null"...) }

func (w *Writer) Int64Val(n int64) { w.B = strconv.AppendInt(w.B, n, 10) }

func (w *Writer) Uint64Val(n uint64) { w.B = strconv.AppendUint(w.B, n, 10) }

// Float64Val writes a float64, always including a radix point (e.g. 1.0 not 1)
// to preserve type information for ES dynamic mapping.
func (w *Writer) Float64Val(val float64) {
	if math.IsInf(val, 0) || math.IsNaN(val) {
		w.B = append(w.B, "null"...)
		return
	}
	start := len(w.B)
	w.B = strconv.AppendFloat(w.B, val, 'g', -1, 64)
	num := w.B[start:]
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
		w.B = append(w.B, '.', '0')
		at := start + expIdx
		copy(w.B[at+2:], w.B[at:len(w.B)-2])
		w.B[at], w.B[at+1] = '.', '0'
	}
}

func (w *Writer) ArrayComma(first bool) bool {
	if !first {
		w.B = append(w.B, ',')
	}
	return false
}

// JSONString writes a JSON-escaped string (with surrounding quotes).
// Uses the same HTML-safe escaping as go-structform and go-fastjson.
func (w *Writer) JSONString(s string) { w.B = appendQuoted(w.B, s) }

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
		c := s[i]
		if c < utf8.RuneSelf {
			if escapeTable[c] == 0 {
				i++
				continue
			}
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

// escapeTable is non-zero for bytes that need escaping or are not ASCII
// (those are handled by the slower per-byte path): control characters, '"',
// '\\', '&', '<', '>' and every byte >= utf8.RuneSelf.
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
