// Placeholder lessons. The real content pipeline will convert the BSD-licensed
// Tour of Go sources (golang.org/x/website/tour) at build time, with attribution.
export interface Lesson {
  id: string;
  title: string;
  body: string; // HTML
  code: string;
}

export const lessons: Lesson[] = [
  {
    id: "hello",
    title: "Hello, editor",
    body: `<p>Welcome! This editor understands Go. Try:</p>
<ul>
<li><kbd>Ctrl/⌘ Enter</kbd> run the program</li>
<li><kbd>Shift Alt F</kbd> format with gofmt</li>
<li><kbd>Alt ←/→</kbd> previous / next lesson</li>
<li>Toggle <b>Vim</b> in the toolbar, then try <code>:run</code>, <code>:format</code>, <code>:next</code></li>
</ul>
<p>Introduce a syntax error to see live diagnostics.</p>`,
    code: `package main

import "fmt"

func main() {
	fmt.Println("Hello, 世界")
}
`,
  },
  {
    id: "loops",
    title: "Loops",
    body: `<p>Go has only one looping construct, the <code>for</code> loop. Since Go 1.22 you can also range over an integer.</p>`,
    code: `package main

import "fmt"

func main() {
	sum := 0
	for i := range 10 {
		sum += i
	}
	fmt.Println(sum)
}
`,
  },
  {
    id: "goroutines",
    title: "Goroutines",
    body: `<p>A goroutine is a lightweight thread managed by the Go runtime. Output timing is replayed from the playground.</p>`,
    code: `package main

import (
	"fmt"
	"time"
)

func say(s string) {
	for range 3 {
		time.Sleep(100 * time.Millisecond)
		fmt.Println(s)
	}
}

func main() {
	go say("world")
	say("hello")
}
`,
  },
];
