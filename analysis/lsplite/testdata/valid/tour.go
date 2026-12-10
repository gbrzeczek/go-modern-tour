// Programs in the style of the Tour's exercises, using its helper packages.
package main

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"math/cmplx"
	"strings"
	"sync"
	"time"

	"golang.org/x/tour/pic"
	"golang.org/x/tour/reader"
	"golang.org/x/tour/tree"
	"golang.org/x/tour/wc"
)

type MyReader struct{}

func (MyReader) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'A'
	}
	return len(b), nil
}

type Image struct{ w, h int }

func (i Image) ColorModel() color.Model { return color.RGBAModel }
func (i Image) Bounds() image.Rectangle { return image.Rect(0, 0, i.w, i.h) }
func (i Image) At(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y), 255, 255} }

type ErrNegativeSqrt float64

func (e ErrNegativeSqrt) Error() string {
	return fmt.Sprint("cannot Sqrt negative number: ", float64(e))
}

type SafeCounter struct {
	mu sync.Mutex
	v  map[string]int
}

func Walk(t *tree.Tree, ch chan int) {
	if t == nil {
		return
	}
	Walk(t.Left, ch)
	ch <- t.Value
	Walk(t.Right, ch)
}

func Pic(dx, dy int) [][]uint8 {
	p := make([][]uint8, dy)
	for y := range p {
		p[y] = make([]uint8, dx)
	}
	return p
}

func WordCount(s string) map[string]int {
	m := map[string]int{}
	for _, w := range strings.Fields(s) {
		m[w]++
	}
	return m
}

func main() {
	reader.Validate(MyReader{})
	pic.Show(Pic)
	pic.ShowImage(Image{256, 256})
	wc.Test(WordCount)
	ch := make(chan int)
	go func() { Walk(tree.New(1), ch); close(ch) }()
	for v := range ch {
		fmt.Println(v)
	}
	c := SafeCounter{v: map[string]int{}}
	c.mu.Lock()
	c.v["k"]++
	c.mu.Unlock()
	fmt.Println(cmplx.Sqrt(-1), math.Pi, ErrNegativeSqrt(-2), time.Now().Weekday())
	var r io.Reader = strings.NewReader("x")
	_ = r
	select {
	case <-time.After(10 * time.Millisecond):
	default:
	}
}
