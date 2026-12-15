// Package wire reads and writes the messages of the serve protocol.
//
// A message is its body's length in decimal, a newline, and the body. A body
// is a list of fields, each its length in decimal, a colon, and its bytes.
package wire

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// MaxMessage is the largest body a request may have. A longer one is taken
// for broken framing: skipping it would mean reading it all anyway.
const MaxMessage = 64 << 20

// maxDigits is enough for any length up to MaxMessage. More digits than that
// can only be a broken or hostile stream.
const maxDigits = 9

// ErrFraming means the stream can't be read as messages any more, so the
// reader can't tell where the next request starts.
var ErrFraming = errors.New("broken framing")

// ReadMessage reads one message body. It returns io.EOF only when the stream
// ends cleanly between two messages.
func ReadMessage(r *bufio.Reader) ([]byte, error) {
	n, err := readLength(r, '\n')
	if err != nil {
		return nil, err
	}
	if n > MaxMessage {
		return nil, fmt.Errorf("%w: a message of %d bytes is over the limit of %d", ErrFraming, n, MaxMessage)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, fmt.Errorf("%w: the stream ended inside a message", ErrFraming)
	}
	return body, nil
}

func readLength(r *bufio.Reader, end byte) (int, error) {
	digits := 0
	n := 0
	for {
		c, err := r.ReadByte()
		if err != nil {
			if err == io.EOF && digits == 0 {
				return 0, io.EOF
			}
			return 0, fmt.Errorf("%w: the stream ended inside a length", ErrFraming)
		}
		if c == end && digits > 0 {
			return n, nil
		}
		if c < '0' || c > '9' || digits == maxDigits {
			return 0, fmt.Errorf("%w: unexpected byte %q in a length", ErrFraming, c)
		}
		n = n*10 + int(c-'0')
		digits++
	}
}

// Fields splits a body into its fields. An error here leaves the stream
// intact: the body was read whole, so only this request is wrong.
func Fields(body []byte) ([][]byte, error) {
	var fields [][]byte
	for len(body) > 0 {
		digits := 0
		n := 0
		for digits < len(body) && body[digits] != ':' {
			c := body[digits]
			if c < '0' || c > '9' || digits == maxDigits {
				return nil, fmt.Errorf("unexpected byte %q in a field's length", c)
			}
			n = n*10 + int(c-'0')
			digits++
		}
		if digits == 0 || digits == len(body) {
			return nil, errors.New("a field has no length")
		}
		rest := body[digits+1:]
		if n > len(rest) {
			return nil, fmt.Errorf("a field of %d bytes is longer than what is left of the message", n)
		}
		fields = append(fields, rest[:n:n])
		body = rest[n:]
	}
	return fields, nil
}

// WriteMessage writes fields as one message.
func WriteMessage(w io.Writer, fields ...[]byte) error {
	size := 0
	for _, f := range fields {
		size += len(strconv.Itoa(len(f))) + 1 + len(f)
	}
	buf := make([]byte, 0, size+12)
	buf = strconv.AppendInt(buf, int64(size), 10)
	buf = append(buf, '\n')
	for _, f := range fields {
		buf = strconv.AppendInt(buf, int64(len(f)), 10)
		buf = append(buf, ':')
		buf = append(buf, f...)
	}
	_, err := w.Write(buf)
	return err
}
