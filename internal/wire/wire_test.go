package wire

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func encode(t *testing.T, fields ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	bs := make([][]byte, len(fields))
	for i, f := range fields {
		bs[i] = []byte(f)
	}
	if err := WriteMessage(&b, bs...); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestExample(t *testing.T) {
	got := string(encode(t, "fs.list", "/srv/my plugins"))
	if want := "27\n7:fs.list15:/srv/my plugins"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	cases := [][]string{
		{"op"},
		{"op", ""},
		{"", "", ""},
		{"op", "a\nb", "nul\x00byte", "\xff\xfe not utf-8", "12:3:", "colon:"},
		{},
	}
	var stream []byte
	for _, c := range cases {
		stream = append(stream, encode(t, c...)...)
	}
	for _, r := range []io.Reader{bytes.NewReader(stream), iotest.OneByteReader(bytes.NewReader(stream)), iotest.HalfReader(bytes.NewReader(stream))} {
		br := bufio.NewReader(r)
		for _, c := range cases {
			body, err := ReadMessage(br)
			if err != nil {
				t.Fatal(err)
			}
			fields, err := Fields(body)
			if err != nil {
				t.Fatal(err)
			}
			if len(fields) != len(c) {
				t.Fatalf("got %q, want %q", fields, c)
			}
			for i := range c {
				if string(fields[i]) != c[i] {
					t.Fatalf("field %d: got %q, want %q", i, fields[i], c[i])
				}
			}
		}
		if _, err := ReadMessage(br); err != io.EOF {
			t.Fatalf("at the end: %v, want io.EOF", err)
		}
	}
}

func TestBrokenFraming(t *testing.T) {
	for _, s := range []string{
		"\n",                 // no length
		"x\n",                // not a number
		"-1\n",               // no signs
		"5\r\nhello",         // CR
		"5\nhel",             // ends inside the body
		"12",                 // ends inside the length
		"1234567890\n",       // too many digits
		"67108865\n",         // over the limit
		" 5\nhello",          // space
		"0000000000001\nx",   // too many digits even if small
		"99999999\n" + "abc", // over the limit
	} {
		_, err := ReadMessage(bufio.NewReader(strings.NewReader(s)))
		if !errors.Is(err, ErrFraming) {
			t.Errorf("%q: got %v, want ErrFraming", s, err)
		}
	}
}

func TestBadBody(t *testing.T) {
	for _, s := range []string{
		"3",           // no colon
		":abc",        // no length
		"5:abc",       // longer than the rest
		"2:ab3",       // trailing garbage
		"x:a",         // not a number
		"1234567890:", // too many digits
	} {
		if _, err := Fields([]byte(s)); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
	if f, err := Fields(nil); err != nil || len(f) != 0 {
		t.Errorf("empty body: %q, %v", f, err)
	}
}
