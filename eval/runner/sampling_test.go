package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/types"
)

// TestSamplingAndStepRangeAreSummarised is the report half of #371: the
// configuration's sampling plan reaches the summary, and the step range over
// the same non-killed attempts is carried beside the median.
func TestSamplingAndStepRangeAreSummarised(t *testing.T) {
	steps := []int{4, 20, 17, 24}
	results := make([]runResult, 0, len(steps))
	for rep, step := range steps {
		results = append(results, attemptIn("build", "a", rep, true, step, 100, "final"))
	}
	temp, seed := 0.2, 3
	report, err := summarise(results, []configuration{{
		Name: "build", Mode: "build", Temperature: &temp, Seed: &seed,
	}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := report.Configurations[0]
	if cfg.MinSteps == nil || *cfg.MinSteps != 4 || cfg.MaxSteps == nil || *cfg.MaxSteps != 24 {
		t.Fatalf("config step range = %v..%v, want 4..24", cfg.MinSteps, cfg.MaxSteps)
	}
	if len(cfg.Tasks) != 1 || cfg.Tasks[0].MinSteps == nil || *cfg.Tasks[0].MinSteps != 4 ||
		cfg.Tasks[0].MaxSteps == nil || *cfg.Tasks[0].MaxSteps != 24 {
		t.Fatalf("task step range = %+v", cfg.Tasks)
	}
	if cfg.Sampling == nil || cfg.Sampling.Temperature == nil || *cfg.Sampling.Temperature != 0.2 ||
		cfg.Sampling.Seed == nil || *cfg.Sampling.Seed != 3 {
		t.Fatalf("sampling = %+v", cfg.Sampling)
	}
	if report.Reps != 4 {
		t.Fatalf("reps = %d, want 4", report.Reps)
	}
	var out strings.Builder
	printMarkdown(&out, report)
	text := out.String()
	if !strings.Contains(text, "20 (4–24)") {
		t.Fatalf("the summary does not show median and range:\n%s", text)
	}
	if !strings.Contains(text, "temperature 0.2, seed 3") {
		t.Fatalf("the summary does not show the sampling plan:\n%s", text)
	}
}

// TestOneRepSaysSingleDraw: a range from one repetition is not a range; the
// report must say so, not print the same number twice as if it were measured.
func TestOneRepSaysSingleDraw(t *testing.T) {
	report, err := summarise(
		[]runResult{attemptIn("build", "a", 0, true, 7, 10, "final")},
		[]configuration{{Name: "build"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	printMarkdown(&out, report)
	if !strings.Contains(out.String(), "7 (single draw)") {
		t.Fatalf("a one-rep report did not say single draw:\n%s", out.String())
	}
}

func setSampling(report *baselineReport, name string, sampling *types.Sampling) {
	for i := range report.Configurations {
		if report.Configurations[i].Name == name {
			report.Configurations[i].Sampling = sampling
		}
	}
}

// TestSamplingMismatchIsPerConfiguration: a changed sampling plan makes that
// configuration's task rows inconclusive, not the whole report. A baseline
// with no sampling recorded is unknown, not different.
func TestSamplingMismatchIsPerConfiguration(t *testing.T) {
	baseline := reportOf("",
		outcomeCase{"build", "a", 2, 2},
		outcomeCase{"extra", "a", 2, 2},
	)
	current := reportOf("",
		outcomeCase{"build", "a", 0, 2},
		outcomeCase{"extra", "a", 0, 2},
	)
	oldBuild := &types.Sampling{Temperature: floatPtr(0.2)}
	newBuild := &types.Sampling{Temperature: floatPtr(0.8)}
	same := &types.Sampling{Temperature: floatPtr(0.2)}
	setSampling(&baseline, "build", oldBuild)
	setSampling(&current, "build", newBuild)
	setSampling(&baseline, "extra", same)
	setSampling(&current, "extra", same)

	reg := compareBaselines(baseline, current)
	if !reg.Comparable {
		t.Fatal("a sampling mismatch made the whole report incomparable")
	}
	if len(reg.SamplingMismatch) != 1 || !strings.Contains(reg.SamplingMismatch[0], "build") {
		t.Fatalf("sampling mismatch = %v", reg.SamplingMismatch)
	}
	if len(reg.Regressed) != 1 || reg.Regressed[0] != "extra/a" {
		t.Fatalf("regressed = %v, want only extra/a; build/a must be inconclusive", reg.Regressed)
	}

	old := reportOf("", outcomeCase{"build", "a", 2, 2})
	now := reportOf("", outcomeCase{"build", "a", 0, 2})
	setSampling(&now, "build", newBuild)
	if got := compareBaselines(old, now); len(got.SamplingMismatch) != 0 {
		t.Fatalf("an old report's missing sampling was treated as a difference: %v", got.SamplingMismatch)
	}
}

// TestRenderOfAnOlderBaselineAddsTheRangeAndSaysSamplingNotRecorded: the
// committed baseline has results but no min/max fields and no sampling. A
// re-render derives the first from results and says the second is not recorded.
func TestRenderOfAnOlderBaselineAddsTheRangeAndSaysSamplingNotRecorded(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "baseline.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := renderBaseline(dir); err != nil {
		t.Fatalf("render: %v", err)
	}
	markdown, err := os.ReadFile(filepath.Join(dir, "BASELINE.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(markdown)
	if !strings.Contains(text, "sampling not recorded") {
		t.Fatalf("the old baseline did not say sampling is not recorded:\n%s", text)
	}
	rendered, err := os.ReadFile(filepath.Join(dir, "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got baselineReport
	if err := json.Unmarshal(rendered, &got); err != nil {
		t.Fatal(err)
	}
	foundRange := false
	for _, cfg := range got.Configurations {
		if cfg.MinSteps != nil && cfg.MaxSteps != nil && *cfg.MinSteps != *cfg.MaxSteps {
			foundRange = true
		}
	}
	if !foundRange {
		t.Fatalf("re-rendering did not derive a step range from results: %+v", got.Configurations)
	}
}

// TestVariantsAndWorkConfigCarrySamplingPointers: both access paths a user has
// (config file and variant) must accept temperature 0 / seed 0 instead of
// dropping them as "unset".
func TestVariantsAndWorkConfigCarrySamplingPointers(t *testing.T) {
	path := writeVariants(t, `[
		{"name": "a", "mode": "build", "temperature": 0, "seed": 0, "max_tokens": 1234},
		{"name": "b", "mode": "build"}
	]`)
	configs, err := loadVariants(path)
	if err != nil {
		t.Fatalf("loadVariants: %v", err)
	}
	if configs[0].Temperature == nil || *configs[0].Temperature != 0 ||
		configs[0].Seed == nil || *configs[0].Seed != 0 {
		t.Fatalf("variant sampling = %v / %v, want explicit zeros", configs[0].Temperature, configs[0].Seed)
	}
	if configs[1].Temperature != nil || configs[1].Seed != nil {
		t.Fatal("an unset variant gained sampling values")
	}
	if configs[0].MaxTokens != 1234 || configs[1].MaxTokens != 0 {
		t.Fatalf("variant max_tokens = %d / %d, want 1234 / unset", configs[0].MaxTokens, configs[1].MaxTokens)
	}

	work := t.TempDir()
	zero, zeroSeed := 0.0, 0
	cfg := configuration{Name: "build", Mode: "build", Temperature: &zero, Seed: &zeroSeed, MaxTokens: 4321}
	if err := writeWorkConfig(work, filepath.Join(work, "records"), cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(work, ".tinycode", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Agents map[string]map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	build := doc.Agents["build"]
	if build == nil {
		t.Fatalf("a sampling-only variant wrote no agents block:\n%s", data)
	}
	if v, ok := build["temperature"]; !ok || v != 0.0 {
		t.Fatalf("agents.build.temperature = %v (present=%v), want explicit 0", v, ok)
	}
	if v, ok := build["seed"]; !ok || v != 0.0 {
		t.Fatalf("agents.build.seed = %v (present=%v), want explicit 0", v, ok)
	}
	if v, ok := build["max_tokens"]; !ok || v != float64(4321) {
		t.Fatalf("agents.build.max_tokens = %v (present=%v), want 4321", v, ok)
	}
}

func floatPtr(value float64) *float64 { return &value }
