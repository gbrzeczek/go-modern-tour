package gencontent

// An override replaces text of a Tour source file before it is parsed.
// Old must occur exactly once in the file, so a change upstream fails the
// conversion instead of silently leaving stale text. Why is shown on the
// attribution page: the Tour's BSD license asks for nothing of the sort,
// but readers should know where our text differs from the original.
type override struct {
	File, Old, New, Why string
}

// overrides adapt text that describes the official Tour's own user
// interface (its buttons, menus and shortcuts) or its distribution to this
// site. Lesson content about Go is never changed here.
var overrides = []override{
	{
		File: "welcome.article",
		Why:  `"Hello, 世界": describes this site's editor (shortcuts, vim, language features) instead of the official Tour's buttons and menus.`,
		Old: `Welcome to a tour of the [[/][Go programming language]].

The tour is divided into a list of modules that you can
access by clicking on
[[javascript:highlight(".logo")][A Tour of Go]] on the top left of the page.

You can also view the table of contents at any time by clicking on the [[javascript:highlightAndClick(".nav")][menu]] on the top right of the page.

Throughout the tour you will find a series of slides and exercises for you
to complete.

You can navigate through them using

- [[javascript:highlight(".prev-page")]["previous"]] or ` + "`PageUp`" + ` to go to the previous page,

- [[javascript:highlight(".next-page")]["next"]] or ` + "`PageDown`" + ` to go to the next page.

The tour is interactive. Click the
[[javascript:highlightAndClick("#run")][Run]] button now
(or press ` + "`Shift`" + ` + ` + "`Enter`" + `) to compile and run the program on
#appengine: a remote server.
your computer.
The result is displayed below the code.

These example programs demonstrate different aspects of Go. The programs in the tour are meant to be starting points for your own experimentation.

Edit the program and run it again.

When you click on [[javascript:highlightAndClick("#format")][Format]]
(shortcut: ` + "`Ctrl`" + ` + ` + "`Enter`" + `), the text in the editor is formatted using the
[[/cmd/gofmt/][gofmt]] tool. You can switch syntax highlighting on and off
by clicking on the [[javascript:highlightAndClick(".syntax-checkbox")][syntax]] button.

When you're ready to move on, click the [[javascript:highlightAndClick(".next-page")][right arrow]] below or type the ` + "`PageDown`" + ` key.
`,
		New: `Welcome to a tour of the [[/][Go programming language]].

This site is an independent, modernized take on _A_Tour_of_Go_: the lessons are
the Tour's, and the editor next to this text understands Go.
The [[tour:toc][lesson list]] in the top left shows every chapter;
the buttons below each page, or ` + "`Alt`" + ` + ` + "`←`" + ` and ` + "`Alt`" + ` + ` + "`→`" + `, go to the previous and next page.

Throughout the tour you will find a series of slides and exercises for you
to complete.

The tour is interactive. Click the *Run* button now
(or press ` + "`Ctrl`" + ` + ` + "`Enter`" + `, ` + "`⌘`" + ` + ` + "`Enter`" + ` on a Mac) to compile and run the program on
the Go Playground, a remote server.
The result is displayed below the code.

These example programs demonstrate different aspects of Go. The programs in the tour are meant to be starting points for your own experimentation.

Edit the program and run it again. As you type, the editor checks the program
and shows the compiler's errors, completes names (adding imports when needed),
shows documentation when you hover over a name, and renames with ` + "`F2`" + `.
Your changes to each program are kept in this browser; *Reset* restores the original.

` + "`Shift`" + ` + ` + "`Alt`" + ` + ` + "`F`" + ` formats the program with the
[[/cmd/gofmt/][gofmt]] tool. Turn on *Vim* in the top bar for vim key bindings,
with ` + "`:run`" + `, ` + "`:format`" + `, ` + "`:next`" + `, ` + "`:prev`" + ` and ` + "`:reset`" + `.

When you're ready to move on, click *Next* below or press ` + "`Alt`" + ` + ` + "`→`" + `.
`,
	},
	{
		File: "welcome.article",
		Why:  `"Go local" is left out: it links to translations of the official Tour.`,
		Old: `* Go local

The tour is available in other languages:

- [[https://go-tour-br.appspot.com/][Brazilian Portuguese — Português do Brasil]]
- [[https://go-tour-ca.appspot.com/][Catalan — Català]]
- [[https://go-tour-cz.appspot.com/][Czech — Česky]]
- [[https://fr-go-dev.shuijingwanwq.com/tour][French — Français]]
- [[https://de-go-dev.shuijingwanwq.com/tour][German — Deutsch]]
- [[https://go-tour-id2.appspot.com/][Indonesian — Bahasa Indonesia]]
- [[https://go-tour-jp.appspot.com/][Japanese — 日本語]]
- [[https://ko-go-dev.shuijingwanwq.com/tour][Korean — 한국어]]
- [[https://go-tour-pl1.appspot.com/][Polish — Polski]]
- [[https://go-tour-ru.onrender.com/][Russian — Русский]]
- [[https://go-dev.shuijingwanwq.com/tour][Simplified Chinese — 简体中文]]
- [[https://go-tour-lat.appspot.com/][Spanish — Español]]
- [[https://go-tour-th.appspot.com/][Thai — ภาษาไทย]]
- [[https://go-tour-ua-translation.lm.r.appspot.com/][Ukrainian — Українською]]

Click the [[javascript:highlightAndClick(".next-page")]["next"]] button or type ` + "`PageDown`" + ` to continue.

`,
		New: ``,
	},
	{
		File: "welcome.article",
		Why:  `"Go offline" is left out: it explains how to install the official Tour.`,
		Old: `#appengine: * Go offline (optional)
#appengine:
#appengine: This tour is also available as a stand-alone program that you can use
#appengine: without access to the internet. It builds and runs the code samples on
#appengine: your own machine.
#appengine:
#appengine: To run the tour locally, you'll need to first
#appengine: [[/doc/install][install Go]] and then run:
#appengine:
#appengine:   go install golang.org/x/website/tour@latest
#appengine:
#appengine: This will place a ` + "`tour`" + ` binary in your
#appengine: [[/cmd/go/#hdr-GOPATH_and_Modules][GOPATH]]'s ` + "`bin`" + ` directory.
#appengine: When you run the tour program, it will open a web browser displaying
#appengine: your local version of the tour.
#appengine:
#appengine: Of course, you can continue to take the tour through this web site.

`,
		New: ``,
	},
	{
		File: "welcome.article",
		Why:  `"Congratulations": points to this site's lesson list instead of the official Tour's logo.`,
		Old: `Now click on [[javascript:highlightAndClick(".logo")][A Tour of Go]] to find out what else
you can learn about Go, or go directly to the [[javascript:click('.next-page')][next lesson]].`,
		New: `Now open the [[tour:toc][lesson list]] to find out what else
you can learn about Go, or go directly to the [[tour:next][next lesson]].`,
	},
}

// partTitles renames parts (the Tour's modules) whose title names the
// official Tour's interface.
var partTitles = map[string]string{
	"mechanics": "Getting started",
}

// imageAlt gives the Tour's images a text alternative (the sources have
// none), keyed by file name.
var imageAlt = map[string]string{
	"tree.png": "Two binary trees of different shapes, both storing the sequence 1, 1, 2, 3, 5, 8, 13.",
}

// checks maps exercise programs to their check (web/src/content/checks/<name>.go).
var checks = map[string]string{
	"moretypes/exercise-slices.go":                    "slices",
	"moretypes/exercise-maps.go":                      "maps",
	"methods/exercise-reader.go":                      "reader",
	"methods/exercise-images.go":                      "images",
	"concurrency/exercise-equivalent-binary-trees.go": "trees",
	"methods/exercise-stringer.go":                    "stringers",
	"methods/exercise-rot-reader.go":                  "rot13",
	"flowcontrol/exercise-loops-and-functions.go":     "loops",
	"methods/exercise-errors.go":                      "errors",
	"moretypes/exercise-fibonacci-closure.go":         "fibonacci",
	"concurrency/exercise-web-crawler.go":             "crawler",
}
