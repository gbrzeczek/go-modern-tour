//go:build tourdeps

package gendata

// Keeps golang.org/x/tour in go.mod (go mod tidy honours build tags) so
// Generate can load its packages. Never built.
import (
	_ "golang.org/x/tour/pic"
	_ "golang.org/x/tour/reader"
	_ "golang.org/x/tour/tree"
	_ "golang.org/x/tour/wc"
)
