// Check for "Exercise: rot13Reader": reading from a rot13Reader must give
// the wrapped reader's bytes with letters rotated by 13 places.
// Needs: a method Read([]byte) (int, error) on rot13Reader or *rot13Reader

package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing/iotest"
)

func init() {
	ok := true
	report := func(name, msg string) {
		if msg != "" {
			ok = false
			fmt.Printf("FAIL %s: %s\n", name, msg)
		} else {
			fmt.Printf("ok   %s\n", name)
		}
	}
	const (
		letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
		rotated = "nopqrstuvwxyzabcdefghijklmNOPQRSTUVWXYZABCDEFGHIJKLM"
		others  = "0123456789 .,!?-_\n\t@[`{"
	)
	for _, c := range []struct{ name, in, want string }{
		{"the secret message decodes", "Lbh penpxrq gur pbqr!", "You cracked the code!"},
		{"every letter rotates, both cases", letters, rotated},
		{"other bytes stay as they are", others, others},
	} {
		report(c.name, tourcheckRot(strings.NewReader(c.in), 512, c.want))
	}
	report("works with 1-byte reads", tourcheckRot(strings.NewReader(letters), 1, rotated))
	report("rotates the bytes read with io.EOF too", tourcheckRot(iotest.DataErrReader(strings.NewReader(letters)), 512, rotated))
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

// tourcheckRot reads all of rot13Reader{in} with a buffer of size n.
func tourcheckRot(in io.Reader, n int, want string) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	var r io.Reader = &rot13Reader{in}
	var got []byte
	buf := make([]byte, n)
	for i := 0; i < 10000; i++ {
		k, err := r.Read(buf)
		if k < 0 || k > n {
			return fmt.Sprintf("Read returned n = %d for a buffer of %d bytes", k, n)
		}
		got = append(got, buf[:k]...)
		if err == io.EOF {
			if string(got) != want {
				return fmt.Sprintf("got %q, want %q", got, want)
			}
			return ""
		}
		if err != nil {
			return fmt.Sprintf("read error: %v", err)
		}
	}
	return "no io.EOF after 10000 reads"
}
