// Check for "Exercise: Slices": Pic must return dy slices of dx values.
// Needs: func Pic(dx, dy int) [][]uint8

package main

import (
	"fmt"
	"os"

	"golang.org/x/tour/pic"
)

func init() {
	ok := true
	for _, size := range [][2]int{{256, 256}, {3, 5}, {7, 2}} {
		dx, dy := size[0], size[1]
		msg := tourcheckPic(dx, dy)
		if msg != "" {
			ok = false
			fmt.Printf("FAIL Pic(%d, %d): %s\n", dx, dy, msg)
		} else {
			fmt.Printf("ok   Pic(%d, %d) returns %d rows of %d values\n", dx, dy, dy, dx)
		}
	}
	if !ok {
		os.Exit(1)
	}
	pic.Show(Pic)
	os.Exit(0)
}

func tourcheckPic(dx, dy int) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	p := Pic(dx, dy)
	if len(p) != dy {
		return fmt.Sprintf("got %d rows, want dy = %d", len(p), dy)
	}
	for y, row := range p {
		if len(row) != dx {
			return fmt.Sprintf("row %d has %d values, want dx = %d", y, len(row), dx)
		}
	}
	return ""
}
