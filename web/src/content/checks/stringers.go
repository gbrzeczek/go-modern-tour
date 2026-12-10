// Check for "Exercise: Stringers": IPAddr must print as a dotted quad.
// Needs: a method String() string on IPAddr (value receiver, so IPAddr values are fmt.Stringers)

package main

import (
	"fmt"
	"os"
)

var _ fmt.Stringer = IPAddr{} // the check needs IPAddr to be a fmt.Stringer

func init() {
	ok := true
	for _, c := range []struct {
		ip   IPAddr
		want string
	}{
		{IPAddr{1, 2, 3, 4}, "1.2.3.4"},
		{IPAddr{127, 0, 0, 1}, "127.0.0.1"},
		{IPAddr{8, 8, 8, 8}, "8.8.8.8"},
		{IPAddr{255, 255, 255, 0}, "255.255.255.0"},
		{IPAddr{0, 0, 0, 0}, "0.0.0.0"},
	} {
		got, msg := tourcheckString(c.ip)
		if msg == "" && got != c.want {
			msg = fmt.Sprintf("got %q, want %q", got, c.want)
		}
		if msg == "" {
			if s := fmt.Sprintf("%v", c.ip); s != c.want {
				msg = fmt.Sprintf(`fmt.Sprintf("%%v") gives %q, want %q`, s, c.want)
			}
		}
		name := fmt.Sprintf("IPAddr{%d, %d, %d, %d}", c.ip[0], c.ip[1], c.ip[2], c.ip[3])
		if msg != "" {
			ok = false
			fmt.Printf("FAIL %s: %s\n", name, msg)
		} else {
			fmt.Printf("ok   %s prints as %s\n", name, got)
		}
	}
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

func tourcheckString(ip IPAddr) (s, msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	return ip.String(), ""
}
