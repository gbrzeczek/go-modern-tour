// Check for "Exercise: Errors": Sqrt must return an ErrNegativeSqrt for a
// negative number, whose message is "cannot Sqrt negative number: <x>".
// Needs: func Sqrt(x float64) (float64, error) and type ErrNegativeSqrt float64 with a method Error() string

package main

import (
	"errors"
	"fmt"
	"math"
	"os"
)

var _ error = ErrNegativeSqrt(0) // the check needs ErrNegativeSqrt to be an error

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
	for _, x := range []float64{-2, -0.5} {
		want := fmt.Sprintf("cannot Sqrt negative number: %v", x)
		// Printed first: Error calling fmt.Sprint(e) recurses until the
		// stack overflows, which no check can recover from.
		fmt.Printf("...  calling ErrNegativeSqrt(%v).Error() (a crash here: see the Note about fmt.Sprint(e))\n", x)
		got, msg := tourcheckError(ErrNegativeSqrt(x))
		if msg == "" && got != want {
			msg = fmt.Sprintf("got %q, want %q", got, want)
		}
		report(fmt.Sprintf("ErrNegativeSqrt(%v).Error() is %q", x, want), msg)

		_, err, msg := tourcheckSqrt(x)
		var e ErrNegativeSqrt
		switch {
		case msg != "":
		case err == nil:
			msg = "the error is nil"
		case !errors.As(err, &e):
			msg = fmt.Sprintf("the error is a %T, want an ErrNegativeSqrt", err)
		case float64(e) != x:
			msg = fmt.Sprintf("the error is ErrNegativeSqrt(%v), want ErrNegativeSqrt(%v)", float64(e), x)
		}
		report(fmt.Sprintf("Sqrt(%v) returns ErrNegativeSqrt(%v)", x, x), msg)
	}
	for _, x := range []float64{2, 9, 0.25} {
		z, err, msg := tourcheckSqrt(x)
		switch {
		case msg != "":
		case err != nil:
			msg = fmt.Sprintf("unexpected error %v", err)
		case !(math.Abs(z-math.Sqrt(x)) <= 1e-6*math.Sqrt(x)):
			msg = fmt.Sprintf("got %v, want %v (math.Sqrt)", z, math.Sqrt(x))
		}
		report(fmt.Sprintf("Sqrt(%v) = %v, <nil>", x, math.Sqrt(x)), msg)
	}
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}

func tourcheckError(e error) (s, msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	return e.Error(), ""
}

func tourcheckSqrt(x float64) (z float64, err error, msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint("panic: ", r)
		}
	}()
	z, err = Sqrt(x)
	return z, err, ""
}
