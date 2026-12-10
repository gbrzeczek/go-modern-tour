// Check for "Exercise: Maps": WordCount must count each word of s.
// Needs: func WordCount(s string) map[string]int

package main

import (
	"fmt"
	"os"
	"strings"
)

func init() {
	ok := true
	for _, s := range []string{
		"I am learning Go!",
		"The quick brown fox jumped over the lazy dog.",
		"I ate a donut. Then I ate another donut.",
		"A man a plan a canal panama.",
		"  spaces\tand\ttabs  and\nnewlines ",
		"",
	} {
		want := map[string]int{}
		for _, w := range strings.Fields(s) {
			want[w]++
		}
		got, msg := tourcheckWordCount(s)
		if msg == "" && !tourcheckSameCounts(got, want) {
			msg = fmt.Sprintf("got %v, want %v", got, want)
		}
		if msg != "" {
			ok = false
			fmt.Printf("FAIL WordCount(%q): %s\n", s, msg)
		} else {
			fmt.Printf("ok   WordCount(%q) = %v\n", s, got)
		}
	}
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

func tourcheckWordCount(s string) (m map[string]int, msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	return WordCount(s), ""
}

func tourcheckSameCounts(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range b {
		if a[k] != v {
			return false
		}
	}
	return true
}
