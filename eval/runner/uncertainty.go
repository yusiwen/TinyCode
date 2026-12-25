package main

import (
	"fmt"
	"math/rand"
	"sort"
)

// The confidence intervals roadmap F6 asks for. A task's repetitions are not
// independent draws — they share the task — so the resampling unit is the task,
// not the attempt: draw tasks with replacement, keep each drawn task's attempts,
// recompute the rate, and read the 2.5 and 97.5 percentiles. The seed is fixed so
// a re-render prints the same interval for the same data.
const (
	bootstrapResamples = 1000
	bootstrapSeed      = 20261119
	confidence         = 0.95
)

// interval is a percentile bootstrap confidence interval, as a fraction.
type interval struct {
	Low, High float64
}

// bootstrapMetric computes one rate from a set of task cells.
type bootstrapMetric func([]taskSummary) float64

// bootstrapInterval resamples tasks with replacement and returns the 95%
// percentile interval of metric. The second result is false when there is
// nothing to resample — an empty or one-task set still yields an interval, but an
// empty one is not a measurement.
func bootstrapInterval(tasks []taskSummary, metric bootstrapMetric) (interval, bool) {
	if len(tasks) == 0 || metric == nil {
		return interval{}, false
	}
	rng := rand.New(rand.NewSource(bootstrapSeed))
	n := len(tasks)
	sample := make([]taskSummary, n)
	values := make([]float64, bootstrapResamples)
	for i := range values {
		for j := range sample {
			sample[j] = tasks[rng.Intn(n)]
		}
		values[i] = metric(sample)
	}
	sort.Float64s(values)
	alpha := (1 - confidence) / 2
	lo := values[int(alpha*float64(bootstrapResamples-1))]
	hi := values[int((1-alpha)*float64(bootstrapResamples-1))]
	return interval{Low: lo, High: hi}, true
}

// passRateMetric is the per-attempt pass rate: the attempts that passed divided by
// the attempts run.
func passRateMetric(tasks []taskSummary) float64 {
	passes, runs := 0, 0
	for _, cell := range tasks {
		passes += cell.Passes
		runs += cell.Reps
	}
	if runs == 0 {
		return 0
	}
	return float64(passes) / float64(runs)
}

// passAtKMetric is the unbiased "at least one of k" estimator, averaged over the
// sampled tasks that have at least k attempts.
func passAtKMetric(k int) bootstrapMetric {
	return func(tasks []taskSummary) float64 {
		sum := 0.0
		count := 0
		for _, cell := range tasks {
			cell := cell
			if cell.Reps < k {
				continue
			}
			sum += 1 - float64(combinations(cell.Reps-cell.Passes, k))/float64(combinations(cell.Reps, k))
			count++
		}
		if count == 0 {
			return 0
		}
		return sum / float64(count)
	}
}

// passCaretKMetric is "every one of k solved", averaged over the sampled tasks
// that have at least k attempts.
func passCaretKMetric(k int) bootstrapMetric {
	return func(tasks []taskSummary) float64 {
		sum := 0.0
		count := 0
		for _, cell := range tasks {
			cell := cell
			if cell.Reps < k {
				continue
			}
			sum += float64(combinations(cell.Passes, k)) / float64(combinations(cell.Reps, k))
			count++
		}
		if count == 0 {
			return 0
		}
		return sum / float64(count)
	}
}

// printRate renders a rate estimate with its interval beside it: "97% [86–100]".
// Without an interval (nothing to resample) it falls back to the bare percentage.
func printRate(estimate float64, tasks []taskSummary, metric bootstrapMetric) string {
	if iv, ok := bootstrapInterval(tasks, metric); ok {
		return fmt.Sprintf("%.0f%% [%.0f–%.0f]", estimate*100, iv.Low*100, iv.High*100)
	}
	return fmt.Sprintf("%.0f%%", estimate*100)
}
