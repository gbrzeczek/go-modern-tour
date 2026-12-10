// Check for "Exercise: Readers": MyReader must emit an infinite stream of 'A'.
// Needs: a method Read([]byte) (int, error) on MyReader

package main

import (
	"fmt"
	"io"
	"os"
)

func init() {
	var r io.Reader = MyReader{}
	ok := true
	report := func(name, msg string) {
		if msg != "" {
			ok = false
			fmt.Printf("FAIL %s: %s\n", name, msg)
		} else {
			fmt.Printf("ok   %s\n", name)
		}
	}
	report("Read fills a 3-byte buffer with 'A'", tourcheckRead(r, 3, 1))
	report("1 MB read in 1 KB chunks is all 'A', without errors", tourcheckRead(r, 1024, 1024))
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

// tourcheckRead calls Read calls times with a buffer of size n.
func tourcheckRead(r io.Reader, n, calls int) (msg string) {
	defer func() {
		if p := recover(); p != nil {
			msg = fmt.Sprint("panic: ", p)
		}
	}()
	b := make([]byte, n)
	total := 0
	for i := 0; i < calls; i++ {
		got, err := r.Read(b)
		if got < 0 || got > n {
			return fmt.Sprintf("Read returned n = %d for a buffer of %d bytes", got, n)
		}
		for j, v := range b[:got] {
			if v != 'A' {
				return fmt.Sprintf("got byte %q at offset %d, want 'A'", v, total+j)
			}
		}
		total += got
		if err != nil {
			return fmt.Sprintf("read error after %d bytes: %v", total, err)
		}
	}
	if total == 0 {
		return fmt.Sprintf("read zero bytes in %d calls", calls)
	}
	return ""
}
