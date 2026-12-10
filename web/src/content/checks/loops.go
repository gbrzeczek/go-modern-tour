// Check for "Exercise: Loops and Functions": Sqrt must come as close to
// math.Sqrt as a float64 allows (stop the loop once z stops changing).
// Needs: func Sqrt(x float64) float64

package main

import (
	"fmt"
	"math"
	"os"
	"time"
)

func init() {
	ok := true
	for _, x := range []float64{1, 2, 3, 4, 10, 0.5, 0.01, 100, 12345.678, 1e6} {
		want := math.Sqrt(x)
		got, msg := tourcheckSqrt(x)
		if msg == "" && !(math.Abs(got-want) <= 1e-6*want) {
			msg = fmt.Sprintf("got %v, want %v (math.Sqrt), off by %.3g", got, want, got-want)
		}
		if msg != "" {
			ok = false
			fmt.Printf("FAIL Sqrt(%v): %s\n", x, msg)
			if msg == tourcheckTimedOut {
				break // the rest would time out too
			}
		} else {
			fmt.Printf("ok   Sqrt(%v) = %v\n", x, got)
		}
	}
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

const tourcheckTimedOut = "no result after 2s: does the loop stop?"

// tourcheckSqrt calls Sqrt with a time limit (a loop whose condition is
// never met runs forever).
func tourcheckSqrt(x float64) (float64, string) {
	type result struct {
		z   float64
		msg string
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- result{msg: fmt.Sprint("panic: ", r)}
			}
		}()
		done <- result{z: Sqrt(x)}
	}()
	select {
	case r := <-done:
		return r.z, r.msg
	case <-time.After(2 * time.Second):
		return 0, tourcheckTimedOut
	}
}
