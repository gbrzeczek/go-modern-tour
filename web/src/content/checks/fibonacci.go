// Check for "Exercise: Fibonacci closure": each closure fibonacci returns
// must produce 0, 1, 1, 2, 3, 5, ... on its own.
// Needs: func fibonacci() func() int

package main

import (
	"fmt"
	"os"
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
	want := make([]int, 30)
	want[1] = 1
	for i := 2; i < len(want); i++ {
		want[i] = want[i-1] + want[i-2]
	}
	f, msg := tourcheckFib()
	if msg == "" {
		msg = tourcheckSeq(f, want)
	}
	report(fmt.Sprintf("the first %d calls give 0, 1, 1, 2, 3, 5, ..., %d", len(want), want[len(want)-1]), msg)
	// A second closure, made after the first was used: it must start over
	// (state kept outside the closure, in package variables, is shared).
	g, msg := tourcheckFib()
	if msg == "" {
		msg = tourcheckSeq(g, want[:10])
	}
	report("a second fibonacci() starts again at 0", msg)
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

func tourcheckFib() (f func() int, msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	if f = fibonacci(); f == nil {
		return nil, "fibonacci() returned nil"
	}
	return f, ""
}

func tourcheckSeq(f func() int, want []int) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	for i, w := range want {
		if got := f(); got != w {
			return fmt.Sprintf("call %d gave %d, want %d", i+1, got, w)
		}
	}
	return ""
}
