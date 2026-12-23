package agent

import (
	"math"

	"github.com/yusiwen/tinycode/types"
)

// defaultMaxTokens is the completion cap a route uses when neither the request,
// the agent nor the route names one. It is the old Agent default, now applied
// after the route's own value has had its chance.
const defaultMaxTokens = 4096

// GenerationSettings is the per-route generation configuration a provider is
// built with. The pointer fields keep "unset" (the provider's own default)
// apart from an explicit zero, which is a real value for temperature and seed.
type GenerationSettings struct {
	MaxTokens        int
	MaxTokensCeiling int
	Temperature      *float64
	Seed             *int
}

// generationDefaults is embedded by every provider so a route's generation
// defaults are read in one place. A request value wins over the route's
// default; that is what lets a failover use the route that actually serves
// the call.
type generationDefaults struct {
	maxTokens        int
	maxTokensCeiling int
	temperature      *float64
	seed             *int
}

// SetGenerationSettings applies the route-level defaults from config. It is
// the seam main.go uses beside SetThinkingBudget after the provider is built.
func (g *generationDefaults) SetGenerationSettings(settings GenerationSettings) {
	g.maxTokens = settings.MaxTokens
	g.maxTokensCeiling = settings.MaxTokensCeiling
	g.temperature = settings.Temperature
	g.seed = settings.Seed
}

// samplingFor resolves the sampling values one call sends: the request when it
// set one, otherwise the route's default. A nil result means the provider's own
// default, which the harness cannot name.
func (g *generationDefaults) samplingFor(req types.ChatRequest) (temperature *float64, seed *int) {
	temperature = g.temperature
	if req.Temperature != nil {
		temperature = req.Temperature
	}
	seed = g.seed
	if req.Seed != nil {
		seed = req.Seed
	}
	return temperature, seed
}

// maxTokensFor resolves the completion cap one call sends: the request, then
// the route's default, then 4096. EmptyRetries is the retry index after a
// consecutive empty response; the provider raises the cap on its own route's
// values because only it knows the default and the ceiling.
func (g *generationDefaults) maxTokensFor(req types.ChatRequest) int {
	base := defaultMaxTokens
	if g.maxTokens > 0 {
		base = g.maxTokens
	}
	if req.MaxTokens > 0 {
		base = req.MaxTokens
	}
	return boostedCap(base, req.EmptyRetries, g.maxTokensCeiling)
}

// boostedCap is the growth ladder: retry k sends min(base × 2^k, ceiling).
// With no configured ceiling the ladder stops at 4×base. A ceiling never
// lowers an explicit base; it only bounds how far the ladder can grow.
func boostedCap(base, retries, ceiling int) int {
	if base <= 0 {
		base = defaultMaxTokens
	}
	if retries <= 0 {
		return base
	}
	if ceiling <= 0 {
		if base > math.MaxInt/4 {
			ceiling = math.MaxInt
		} else {
			ceiling = base * 4
		}
	}
	if ceiling < base {
		ceiling = base
	}
	cap := base
	for i := 0; i < retries && cap < ceiling; i++ {
		if cap > ceiling/2 {
			cap = ceiling
			break
		}
		cap *= 2
	}
	return cap
}

// sentParams describes the generation parameters a call reports as sent.
// SeedSent records that a seed was written on the wire; whether the gateway
// honours it is not observable here.
func sentParams(maxTokens int, temperature *float64, seed *int) *types.SentParams {
	return &types.SentParams{MaxTokens: &maxTokens, Temperature: temperature, Seed: seed, SeedSent: seed != nil}
}
