// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package jsonwriter

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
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
		var got bytes.Buffer
		New(&got).JSONString(s)
		var want bytes.Buffer
		jsonStringReference(New(&want), s)
		assert.Equal(t, want.String(), got.String(), "JSONString(%q)", s)

		for _, first := range []bool{true, false} {
			got.Reset()
			want.Reset()
			New(&got).Key(s, first)
			if !first {
				want.WriteByte(',')
			}
			jsonStringReference(New(&want), s)
			want.WriteByte(':')
			assert.Equal(t, want.String(), got.String(), "Key(%q, %v)", s, first)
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
		var got, want bytes.Buffer
		New(&got).JSONString(string(b))
		jsonStringReference(New(&want), string(b))
		require.Equal(t, want.String(), got.String(), "input %q", b)
		if utf8Valid := json.Valid(got.Bytes()); !utf8Valid {
			t.Fatalf("invalid JSON for %q: %s", b, got.String())
		}
	}
}

// jsonStringReference is the previous Buffer-call based implementation.
func jsonStringReference(w *Writer, s string) {
	w.Buf.WriteByte('"')
	p := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if escapeTable[c] == 0 {
				i++
				continue
			}
			w.Buf.WriteString(s[p:i])
			switch c {
			case '\\':
				w.Buf.WriteString(`\\`)
			case '"':
				w.Buf.WriteString(`\"`)
			case '\b':
				w.Buf.WriteString(`\b`)
			case '\f':
				w.Buf.WriteString(`\f`)
			case '\n':
				w.Buf.WriteString(`\n`)
			case '\r':
				w.Buf.WriteString(`\r`)
			case '\t':
				w.Buf.WriteString(`\t`)
			default:
				w.Buf.WriteString(`\u00`)
				w.Buf.WriteByte(hexChars[c>>4])
				w.Buf.WriteByte(hexChars[c&0xf])
			}
			i++
			p = i
			continue
		}
		runeValue, runeWidth := utf8.DecodeRuneInString(s[i:])
		if runeValue == utf8.RuneError && runeWidth == 1 {
			w.Buf.WriteString(s[p:i])
			w.Buf.WriteString(`\ufffd`)
			i++
			p = i
			continue
		}
		if runeValue == '\u2028' || runeValue == '\u2029' {
			w.Buf.WriteString(s[p:i])
			w.Buf.WriteString(`\u202`)
			w.Buf.WriteByte(hexChars[runeValue&0xf])
			i += runeWidth
			p = i
			continue
		}
		i += runeWidth
	}
	w.Buf.WriteString(s[p:])
	w.Buf.WriteByte('"')
}

var benchStrings = map[string]string{
	"Key":        "attributes.http.request.method",
	"ShortValue": "GET",
	"Message":    "request completed successfully for user 12345 in 35ms",
	"Escapes":    "line1\nline2\t\"quoted\"",
	"JSONBody":   `{"@timestamp":"2026-12-15T11:54:00.123Z","log.level":"info","message":"request completed id=00000001 status=200"}`,
	"UTF8":       "caf\u00e9 r\u00e9sum\u00e9 na\u00efve",
}

func BenchmarkJSONString(b *testing.B) {
	for name, s := range benchStrings {
		b.Run(name, func(b *testing.B) {
			var buf bytes.Buffer
			w := New(&buf)
			b.SetBytes(int64(len(s)))
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if i%1024 == 0 {
					buf.Reset()
				}
				w.JSONString(s)
			}
		})
	}
}

func BenchmarkKey(b *testing.B) {
	var buf bytes.Buffer
	w := New(&buf)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i%1024 == 0 {
			buf.Reset()
		}
		w.Key("attributes.http.request.method", false)
	}
}
