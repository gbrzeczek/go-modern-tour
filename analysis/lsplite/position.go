package lsplite

import "unicode/utf8"

// Position is an LSP position: zero-based line and UTF-16 code unit offset.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// OffsetOf converts an LSP position to a byte offset in src (clamped).
func OffsetOf(src string, p Position) int {
	off, line := 0, 0
	for line < p.Line {
		i := indexByte(src[off:], '\n')
		if i < 0 {
			return len(src)
		}
		off += i + 1
		line++
	}
	units := 0
	for off < len(src) && units < p.Character {
		r, size := utf8.DecodeRuneInString(src[off:])
		if r == '\n' {
			break
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		off += size
	}
	return off
}

// PositionOf converts a byte offset in src to an LSP position.
func PositionOf(src string, offset int) Position {
	if offset > len(src) {
		offset = len(src)
	}
	var p Position
	for i := 0; i < offset; {
		r, size := utf8.DecodeRuneInString(src[i:])
		switch {
		case r == '\n':
			p.Line++
			p.Character = 0
		case r >= 0x10000:
			p.Character += 2
		default:
			p.Character++
		}
		i += size
	}
	return p
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}
