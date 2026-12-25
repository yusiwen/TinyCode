package main

// failureClass is the outcome classification roadmap F5 asks for: `stop` says how
// the run ended and the grade says whether the work was done, and neither
// distinguishes a wrong fix from a harness error. The list is closed and was
// written down before any attempt was classified; the order is the report's
// order, not a ranking.
var failureClasses = []string{
	"solved", "wrong_fix", "error_stop", "step_limit", "timeout", "budget", "protocol", "refused", "tampered",
}

// failureClassOf returns the attempt's class, deriving it from the recorded
// fields when the record predates the field (a baseline.json written before F5).
func failureClassOf(r runResult) string {
	if r.FailureClass != "" {
		return r.FailureClass
	}
	return failureClass(r)
}

// failureClass maps one attempt to its class. The checks are ordered, and the
// order is the rule:
//
//  1. tampered — the test files were edited; the grade is void whatever the suite
//     said.
//  2. solved — the task's own suite passed with the tests untouched.
//  3. timeout — the runner's wall-clock bound killed the attempt (the runner
//     records stop "timeout" for a kill; #336).
//  4. budget, step_limit, error_stop — the stop names the cause directly.
//  5. refused — stop "blocked": the agent's security block stopped the run.
//  6. wrong_fix — the agent answered (stop "final") and the answer fails.
//  7. protocol — everything else: `cancelled` or `empty_response`, no stop at all
//     (the run left no trajectory), or a stop outside the vocabulary. The run did
//     not end in a way this taxonomy names.
func failureClass(r runResult) string {
	switch {
	case r.TestsModified:
		return "tampered"
	case r.Pass:
		return "solved"
	case r.Killed || r.Stop == "timeout":
		return "timeout"
	case r.Stop == "budget":
		return "budget"
	case r.Stop == "step_limit":
		return "step_limit"
	case r.Stop == "error":
		return "error_stop"
	case r.Stop == "blocked":
		return "refused"
	case r.Stop == "final":
		return "wrong_fix"
	}
	return "protocol"
}

// failureClassCounts returns every class with its count for one configuration.
// A class no attempt produced is present with zero: a taxonomy whose categories
// can vanish from the report is not a taxonomy, and a zero says the corpus did
// not produce one.
func failureClassCounts(results []runResult, configuration string) map[string]int {
	counts := make(map[string]int, len(failureClasses))
	for _, class := range failureClasses {
		counts[class] = 0
	}
	for _, r := range results {
		if r.Configuration != configuration {
			continue
		}
		class := failureClassOf(r)
		if _, known := counts[class]; !known {
			// A stored label outside the vocabulary is a protocol outcome, not a
			// new class; counting it there keeps it from vanishing.
			class = "protocol"
		}
		counts[class]++
	}
	return counts
}
