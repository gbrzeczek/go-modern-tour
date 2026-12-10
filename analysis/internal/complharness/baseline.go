package complharness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Baseline is gopls's recorded answers on the fast corpus, so that the
// harness can compare against gopls without running it. It is regenerated
// with `make baseline` whenever the corpus or the generator changes.
type Baseline struct {
	Gopls    string         `json:"gopls"`    // `gopls version` output
	Settings map[string]any `json:"settings"` // initializationOptions used
	// UnimportedSettings are those of the unimported kinds.
	UnimportedSettings map[string]any        `json:"unimportedSettings"`
	Timing             map[string][2]float64 `json:"timing"` // kind -> {p50, p95} in ms (informational)
	Results            []Result              `json:"results"`
}

// NewBaseline records gopls results.
func NewBaseline(version string, rs []Result) *Baseline {
	b := &Baseline{Gopls: version, Settings: GoplsSettings, UnimportedSettings: GoplsUnimportedSettings, Timing: map[string][2]float64{}, Results: rs}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()/10) / 100 }
	for k, group := range ByKind(rs) {
		s := Summarize(group)
		b.Timing[string(k)] = [2]float64{ms(s.P50), ms(s.P95)}
	}
	s := Summarize(rs)
	b.Timing["all"] = [2]float64{ms(s.P50), ms(s.P95)}
	return b
}

// LoadBaseline reads a baseline file.
func LoadBaseline(path string) (*Baseline, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b Baseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return &b, nil
}

// Save writes the baseline with one result per line, so diffs stay readable.
func (b *Baseline) Save(path string) error {
	var buf bytes.Buffer
	head, _ := json.Marshal(struct {
		Gopls              string                `json:"gopls"`
		Settings           map[string]any        `json:"settings"`
		UnimportedSettings map[string]any        `json:"unimportedSettings"`
		Timing             map[string][2]float64 `json:"timing"`
	}{b.Gopls, b.Settings, b.UnimportedSettings, b.Timing})
	buf.Write(head[:len(head)-1])
	buf.WriteString(",\n\"results\": [\n")
	for i, r := range b.Results {
		line, _ := json.Marshal(r)
		buf.Write(line)
		if i < len(b.Results)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("]}\n")
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// Matches reports an error if the baseline was recorded on a different set
// of cases than cases (the corpus or the generator changed).
func (b *Baseline) Matches(cases []Case) error {
	if len(b.Results) != len(cases) {
		return fmt.Errorf("baseline has %d cases, the generator produced %d; run `make baseline`", len(b.Results), len(cases))
	}
	for i, c := range cases {
		if r := b.Results[i]; r.ID != c.ID() || r.Expected != c.Expected {
			return fmt.Errorf("case %d is %s (%s) but the baseline has %s (%s); run `make baseline`", i, c.ID(), c.Expected, r.ID, r.Expected)
		}
	}
	return nil
}
