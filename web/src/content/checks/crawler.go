// Check for "Exercise: Web Crawler": Crawl must fetch in parallel, never
// fetch a URL twice, stay within depth, and return once the crawl is done.
// The check crawls with its own fetcher (the Tour's pages, slowed down).
// Needs: func Crawl(url string, depth int, fetcher Fetcher), with Fetcher's method Fetch(url string) (body string, urls []string, err error)

package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// tourcheckFetcher serves a fixed set of pages, each fetch taking a while,
// and records what was fetched and how many fetches overlapped.
type tourcheckFetcher struct {
	pages map[string][]string // url -> links; missing: not found

	mu               sync.Mutex
	count            map[string]int
	inFlight, most   int
	done             bool // set when Crawl returned
	fetchedAfterDone []string
}

func (f *tourcheckFetcher) Fetch(url string) (string, []string, error) {
	f.mu.Lock()
	f.count[url]++
	if f.done {
		f.fetchedAfterDone = append(f.fetchedAfterDone, url)
	}
	f.inFlight++
	if f.inFlight > f.most {
		f.most = f.inFlight
	}
	f.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	f.mu.Lock()
	f.inFlight--
	f.mu.Unlock()
	links, ok := f.pages[url]
	if !ok {
		return "", nil, fmt.Errorf("not found: %s", url)
	}
	return "page " + url, links, nil
}

// tourcheckCrawl runs Crawl with a time limit and reports what happened.
func tourcheckCrawl(root string, depth int, pages map[string][]string) (f *tourcheckFetcher, msg string) {
	f = &tourcheckFetcher{pages: pages, count: map[string]int{}}
	done := make(chan string, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Sprint("panic: ", r)
			}
		}()
		Crawl(root, depth, f)
		done <- ""
	}()
	select {
	case msg = <-done:
	case <-time.After(3 * time.Second):
		return f, "Crawl did not return within 3s (a deadlock?)"
	}
	f.mu.Lock()
	f.done = true
	busy := f.inFlight
	f.mu.Unlock()
	time.Sleep(300 * time.Millisecond) // fetches still running would show up now
	if msg == "" && busy > 0 {
		msg = fmt.Sprintf("Crawl returned while %d fetches were still running: wait for them, or main may exit first", busy)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if msg == "" && len(f.fetchedAfterDone) > 0 {
		msg = fmt.Sprintf("fetched %v after Crawl returned: wait for the crawl to finish, or main may exit first", f.fetchedAfterDone)
	}
	return f, msg
}

func (f *tourcheckFetcher) twice() []string {
	var out []string
	for u, n := range f.count {
		if n > 1 {
			out = append(out, fmt.Sprintf("%s (%d times)", u, n))
		}
	}
	sort.Strings(out)
	return out
}

func (f *tourcheckFetcher) fetched() []string {
	var out []string
	for u := range f.count {
		out = append(out, u)
	}
	sort.Strings(out)
	return out
}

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
	// The Tour's pages (links point back and forth; /cmd/ is missing).
	const g = "https://golang.org/"
	tour := map[string][]string{
		g:              {g + "pkg/", g + "cmd/"},
		g + "pkg/":     {g, g + "cmd/", g + "pkg/fmt/", g + "pkg/os/"},
		g + "pkg/fmt/": {g, g + "pkg/"},
		g + "pkg/os/":  {g, g + "pkg/"},
	}
	fmt.Println("...  crawling the Tour's pages from", g, "to depth 4")
	f, msg := tourcheckCrawl(g, 4, tour)
	report("Crawl returns once the crawl is done", msg)
	if msg == "" {
		if t := f.twice(); len(t) > 0 {
			msg = "fetched more than once: " + strings.Join(t, ", ")
		}
		report("no URL is fetched twice", msg)
		msg = ""
		if got := f.fetched(); len(got) != 5 {
			msg = fmt.Sprintf("fetched %v, want all 5 URLs (4 pages and the missing /cmd/)", got)
		}
		report("every linked page is fetched", msg)
		msg = ""
		if f.most < 2 {
			msg = "one fetch at a time: fetch the links of a page in parallel (goroutines)"
		}
		report("fetches run in parallel", msg)
	}

	// A chain a -> b -> c -> d: depth 2 fetches a and b only.
	const c = "https://example.com/chain/"
	chain := map[string][]string{c + "a": {c + "b"}, c + "b": {c + "c"}, c + "c": {c + "d"}, c + "d": nil}
	f, msg = tourcheckCrawl(c+"a", 2, chain)
	if got := strings.Join(f.fetched(), " "); msg == "" && got != c+"a "+c+"b" {
		msg = fmt.Sprintf("fetched %q, want a and b", got)
	}
	report("Crawl(a, 2, ...) on a chain a -> b -> c -> d fetches a and b only", msg)
	if !ok {
		os.Exit(1)
	}
	os.Exit(0)
}
