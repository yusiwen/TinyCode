package agent

import "github.com/yusiwen/tinycode/types"

// GenerationSettings is the per-route generation configuration a provider is
// built with. The pointer fields keep "unset" (the provider's own default)
// apart from an explicit zero, which is a real value for temperature and seed.
type GenerationSettings struct {
	Temperature *float64
	Seed        *int
}

// generationDefaults is embedded by every provider so a route's sampling
// defaults are read in one place. A request value wins over the route's
// default; that is what lets a failover use the route that actually serves
// the call.
type generationDefaults struct {
	temperature *float64
	seed        *int
}

// SetGenerationSettings applies the route-level defaults from config. It is
// the seam main.go uses beside SetThinkingBudget after the provider is built.
func (g *generationDefaults) SetGenerationSettings(settings GenerationSettings) {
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

// sentSampling describes the sampling values a call reports as sent. SeedSent
// records that a seed was written on the wire; whether the gateway honours it
// is not observable here.
func sentSampling(temperature *float64, seed *int) *types.SentParams {
	return &types.SentParams{Temperature: temperature, Seed: seed, SeedSent: seed != nil}
}
