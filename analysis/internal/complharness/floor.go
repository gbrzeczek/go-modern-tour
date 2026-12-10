package complharness

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Floor is lsplite's recorded score on the fast corpus: per kind, the number
// of cases and how many rank the expected identifier first and in the top 5.
// `make test` fails if lsplite scores fewer hits than the floor in any kind;
// after an improvement, `make floor` raises it. Counts, not percentages,
// keep it exact.
type Floor map[string]FloorEntry

type FloorEntry struct {
	Cases int `json:"cases"`
	Top1  int `json:"top1"`
	Top5  int `json:"top5"`
}

// NewFloor records results.
func NewFloor(rs []Result) Floor {
	f := Floor{}
	for k, group := range ByKind(rs) {
		s := Summarize(group)
		f[string(k)] = FloorEntry{s.N, s.Top1, s.Top5}
	}
	s := Summarize(rs)
	f["all"] = FloorEntry{s.N, s.Top1, s.Top5}
	return f
}

func LoadFloor(path string) (Floor, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f Floor
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return f, nil
}

func (f Floor) Save(path string) error {
	data, _ := json.MarshalIndent(f, "", "\t")
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// Check compares results against the floor. It returns an error listing
// every kind that got worse (or whose case count changed), and notes for
// kinds that got better.
func (f Floor) Check(rs []Result) (better []string, err error) {
	cur := NewFloor(rs)
	var worse []string
	kinds := make([]string, 0, len(cur))
	for k := range cur {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	for _, k := range kinds {
		c, old := cur[k], f[k]
		switch {
		case c.Cases != old.Cases:
			worse = append(worse, fmt.Sprintf("%s has %d cases, the floor was recorded on %d (corpus changed: run `make floor`)", k, c.Cases, old.Cases))
		case c.Top1 < old.Top1 || c.Top5 < old.Top5:
			worse = append(worse, fmt.Sprintf("%s: top-1 %d (floor %d), top-5 %d (floor %d)", k, c.Top1, old.Top1, c.Top5, old.Top5))
		case c.Top1 > old.Top1 || c.Top5 > old.Top5:
			better = append(better, fmt.Sprintf("%s: top-1 %d (floor %d), top-5 %d (floor %d)", k, c.Top1, old.Top1, c.Top5, old.Top5))
		}
	}
	if len(worse) > 0 {
		return better, fmt.Errorf("lsplite completion is below its recorded floor:\n  %s\nrun with -v to see the cases; if the drop is intended, say why in the commit and run `make floor`", strings.Join(worse, "\n  "))
	}
	return better, nil
}
