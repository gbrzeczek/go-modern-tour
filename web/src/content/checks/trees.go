// Check for "Exercise: Equivalent Binary Trees": Walk must send a tree's
// values in order, and Same must compare two trees' values.
// Needs: func Walk(t *tree.Tree, ch chan int) and func Same(t1, t2 *tree.Tree) bool

package main

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/tour/tree"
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
	for _, k := range []int{1, 3} {
		report(fmt.Sprintf("Walk(tree.New(%d)) sends %d, %d, ..., %d", k, k, 2*k, 10*k), tourcheckWalk(k))
	}
	for _, c := range []struct {
		a, b int
		want bool
	}{{1, 1, true}, {1, 2, false}, {2, 2, true}, {2, 3, false}} {
		report(fmt.Sprintf("Same(tree.New(%d), tree.New(%d)) = %v", c.a, c.b, c.want), tourcheckSame(c.a, c.b, c.want))
	}
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

const tourcheckTimeout = 2 * time.Second

func tourcheckWalk(k int) string {
	ch := make(chan int)
	panicked := make(chan any, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				panicked <- r
			}
		}()
		Walk(tree.New(k), ch)
	}()
	for i := 1; i <= 10; i++ {
		select {
		case v, open := <-ch:
			if !open {
				return fmt.Sprintf("the channel was closed after %d values", i-1)
			}
			if v != i*k {
				return fmt.Sprintf("value %d is %d, want %d", i, v, i*k)
			}
		case r := <-panicked:
			return fmt.Sprint("panic: ", r)
		case <-time.After(tourcheckTimeout):
			return fmt.Sprintf("no value %d after %v", i, tourcheckTimeout)
		}
	}
	return ""
}

func tourcheckSame(a, b int, want bool) string {
	done := make(chan any, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Sprint("panic: ", r)
			}
		}()
		done <- Same(tree.New(a), tree.New(b))
	}()
	select {
	case r := <-done:
		if got, isBool := r.(bool); !isBool {
			return r.(string)
		} else if got != want {
			return fmt.Sprintf("got %v", got)
		}
		return ""
	case <-time.After(tourcheckTimeout):
		return fmt.Sprintf("no result after %v", tourcheckTimeout)
	}
}
