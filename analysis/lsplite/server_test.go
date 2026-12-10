package lsplite

import (
	"strings"
	"testing"
)

func TestPositionRoundTrip(t *testing.T) {
	src := "package main\n\n// héllo 🌍 world\nfunc main() {}\n"
	for off := 0; off <= len(src); off++ {
		if !utf8Boundary(src, off) {
			continue
		}
		if got := OffsetOf(src, PositionOf(src, off)); got != off {
			t.Fatalf("offset %d -> %v -> %d", off, PositionOf(src, off), got)
		}
	}
	if p := PositionOf(src, strings.Index(src, "world")); p.Character != 12 {
		t.Fatalf("emoji should count as 2 UTF-16 units, got %v", p)
	}
}

func utf8Boundary(s string, i int) bool { return i == len(s) || s[i]&0xC0 != 0x80 }

func TestDiagnoseSyntaxError(t *testing.T) {
	d := Diagnose("package main\n\nfunc main() {\n\tfmt.\n}\n")
	if len(d) == 0 {
		t.Fatal("expected a syntax error")
	}
	if d[0].Range.Start.Line != 4 {
		t.Errorf("expected error on line 4 (0-based), got %+v", d[0])
	}
	if len(Diagnose("package main\n\nfunc main() {}\n")) != 0 {
		t.Error("valid file should have no diagnostics")
	}
}

func TestLifecycleAndFormatting(t *testing.T) {
	var notes []string
	s := New(func(m string) { notes = append(notes, m) })
	if r := s.Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); !strings.Contains(r, "documentFormattingProvider") {
		t.Fatalf("bad initialize response: %s", r)
	}
	s.Handle(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///main.go","text":"package main\nfunc main(){x:=1;_=x}\n"}}}`)
	if len(notes) != 1 || !strings.Contains(notes[0], "publishDiagnostics") {
		t.Fatalf("expected diagnostics notification, got %v", notes)
	}
	r := s.Handle(`{"jsonrpc":"2.0","id":2,"method":"textDocument/formatting","params":{"textDocument":{"uri":"file:///main.go"}}}`)
	if !strings.Contains(r, `package main\n\nfunc main() { x := 1; _ = x }\n`) {
		t.Fatalf("unexpected formatting result: %s", r)
	}
	s.Handle(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///main.go"},"contentChanges":[{"range":{"start":{"line":0,"character":8},"end":{"line":0,"character":12}},"text":"demo"}]}}`)
	if !strings.HasPrefix(s.docs["file:///main.go"], "package demo\n") {
		t.Fatalf("incremental change not applied: %q", s.docs["file:///main.go"])
	}
}

func TestCompletionPlumbing(t *testing.T) {
	s := New(func(string) {})
	if r := s.Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); !strings.Contains(r, `"completionProvider"`) {
		t.Fatalf("completionProvider not advertised: %s", r)
	}
	s.Handle(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///main.go","text":"package main\nfunc main(){fmt.}\n"}}}`)
	r := s.Handle(`{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///main.go"},"position":{"line":1,"character":16}}}`)
	if r != `{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[]}}` {
		t.Fatalf("unexpected completion response: %s", r)
	}
}
