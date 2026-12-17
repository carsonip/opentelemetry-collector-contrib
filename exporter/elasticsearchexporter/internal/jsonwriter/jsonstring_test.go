// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package jsonwriter

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJSONStringAndKey(t *testing.T) {
	cases := []string{
		"", "a", "service.name", "0123456789abcdef", "0123456789abcdefg",
		"quote\"inside", "back\\slash", "tab\there", "nl\n", "ctl\x01\x1f",
		"html&<>", "del\x7f", "caf\u00e9", "bad\xffutf8", "ls\u2028ps\u2029",
		"long ascii text with enough bytes to cross several unrolled chunks ok",
		"long ascii text with enough bytes to cross several unrolled chunks\n",
	}
	for _, s := range cases {
		w := New(nil)
		w.JSONString(s)
		var want bytes.Buffer
		jsonStringReference(&want, s)
		assert.Equal(t, want.String(), string(w.Bytes()), "JSONString(%q)", s)

		for _, first := range []bool{true, false} {
			want.Reset()
			w := New(nil)
			w.Key(s, first)
			if !first {
				want.WriteByte(',')
			}
			jsonStringReference(&want, s)
			want.WriteByte(':')
			assert.Equal(t, want.String(), string(w.Bytes()), "Key(%q, %v)", s, first)
		}
	}
}

func TestJSONStringRandomMatchesReference(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	alphabet := []byte("abcXYZ019 ._-/:\"\\\n\t&<>\x00\x1f\x7f\xc3\xa9\xff")
	for range 20000 {
		n := r.IntN(40)
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		w := New(nil)
		w.JSONString(string(b))
		var want bytes.Buffer
		jsonStringReference(&want, string(b))
		require.Equal(t, want.String(), string(w.Bytes()), "input %q", b)
		require.True(t, json.Valid(w.Bytes()), "invalid JSON for %q: %s", b, w.Bytes())
	}
}

// jsonStringReference is the previous Buffer-call based implementation.
func jsonStringReference(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	p := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if escapeTable[c] == 0 {
				i++
				continue
			}
			buf.WriteString(s[p:i])
			switch c {
			case '\\':
				buf.WriteString(`\\`)
			case '"':
				buf.WriteString(`\"`)
			case '\b':
				buf.WriteString(`\b`)
			case '\f':
				buf.WriteString(`\f`)
			case '\n':
				buf.WriteString(`\n`)
			case '\r':
				buf.WriteString(`\r`)
			case '\t':
				buf.WriteString(`\t`)
			default:
				buf.WriteString(`\u00`)
				buf.WriteByte(hexChars[c>>4])
				buf.WriteByte(hexChars[c&0xf])
			}
			i++
			p = i
			continue
		}
		runeValue, runeWidth := utf8.DecodeRuneInString(s[i:])
		if runeValue == utf8.RuneError && runeWidth == 1 {
			buf.WriteString(s[p:i])
			buf.WriteString(`\ufffd`)
			i++
			p = i
			continue
		}
		if runeValue == '\u2028' || runeValue == '\u2029' {
			buf.WriteString(s[p:i])
			buf.WriteString(`\u202`)
			buf.WriteByte(hexChars[runeValue&0xf])
			i += runeWidth
			p = i
			continue
		}
		i += runeWidth
	}
	buf.WriteString(s[p:])
	buf.WriteByte('"')
}

var benchStrings = map[string]string{
	"Key":        "attributes.http.request.method",
	"ShortValue": "GET",
	"Message":    "request completed successfully for user 12345 in 35ms",
	"Escapes":    "line1\nline2\t\"quoted\"",
	"JSONBody":   `{"@timestamp":"2026-12-15T11:54:00.123Z","log.level":"info","message":"request completed id=00000001 status=200"}`,
	"UTF8x4":     strings.Repeat("caf\u00e9 r\u00e9sum\u00e9 ", 4),
	"UTF8x16":    strings.Repeat("caf\u00e9 r\u00e9sum\u00e9 ", 16),
	"UTF8":       "caf\u00e9 r\u00e9sum\u00e9 na\u00efve",
}

func BenchmarkJSONString(b *testing.B) {
	for name, s := range benchStrings {
		b.Run(name, func(b *testing.B) {
			var dst []byte
			b.SetBytes(int64(len(s)))
			b.ReportAllocs()
			for b.Loop() {
				w := New(dst[:0])
				w.JSONString(s)
				dst = w.Bytes()
			}
		})
	}
}

func BenchmarkKey(b *testing.B) {
	var dst []byte
	b.ReportAllocs()
	for b.Loop() {
		w := New(dst[:0])
		w.Key("attributes.http.request.method", false)
		dst = w.Bytes()
	}
}
