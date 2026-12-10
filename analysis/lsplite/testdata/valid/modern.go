// Newer language features and common packages beyond the Tour.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"unsafe"
)

type Pair[K cmp.Ordered, V any] struct {
	Key K
	Val V
}

func SortedPairs[K cmp.Ordered, V any](m map[K]V) []Pair[K, V] {
	var out []Pair[K, V]
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, Pair[K, V]{k, m[k]})
	}
	return out
}

func Count(n int) func(func(int) bool) {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

func main() {
	for i := range Count(3) {
		fmt.Println(i)
	}
	b, err := json.Marshal(SortedPairs(map[string]int{"a": 1}))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	n, _ := strconv.Atoi("42")
	xs := []int{3, 1, 2}
	sort.Ints(xs)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://go.dev", nil)
	fmt.Println(string(b), n, rand.IntN(10), unsafe.Sizeof(n), req.URL, min(1, 2))
}
