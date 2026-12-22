package agent

import (
	"fmt"
	"strings"
	"sync"
)

// ModelPricing defines per-token pricing in USD.
type ModelPricing struct {
	InputPerToken  float64
	OutputPerToken float64
}

func ppm(usdPerMillion float64) float64 {
	return usdPerMillion / 1_000_000
}

var defaultPricing = map[string]ModelPricing{
	"gpt-4o":                     {InputPerToken: ppm(2.50), OutputPerToken: ppm(10.00)},
	"gpt-4o-mini":                {InputPerToken: ppm(0.15), OutputPerToken: ppm(0.60)},
	"gpt-4-turbo":                {InputPerToken: ppm(10.00), OutputPerToken: ppm(30.00)},
	"o1":                         {InputPerToken: ppm(15.00), OutputPerToken: ppm(60.00)},
	"o1-mini":                    {InputPerToken: ppm(3.00), OutputPerToken: ppm(12.00)},
	"claude-sonnet-4-20250514":   {InputPerToken: ppm(3.00), OutputPerToken: ppm(15.00)},
	"claude-3-5-sonnet-20241022": {InputPerToken: ppm(3.00), OutputPerToken: ppm(15.00)},
	"claude-3-haiku-20240307":    {InputPerToken: ppm(0.25), OutputPerToken: ppm(1.25)},
	"claude-3-opus-20240229":     {InputPerToken: ppm(15.00), OutputPerToken: ppm(75.00)},
	"deepseek-chat":              {InputPerToken: ppm(0.27), OutputPerToken: ppm(1.10)},
	"deepseek-reasoner":          {InputPerToken: ppm(0.55), OutputPerToken: ppm(2.19)},
	"moonshot-v1-8k":             {InputPerToken: ppm(1.00), OutputPerToken: ppm(1.00)},
	"moonshot-v1-32k":            {InputPerToken: ppm(2.00), OutputPerToken: ppm(2.00)},
	"moonshot-v1-128k":           {InputPerToken: ppm(5.00), OutputPerToken: ppm(5.00)},
	"glm-4":                      {InputPerToken: ppm(1.00), OutputPerToken: ppm(1.00)},
	"glm-4-flash":                {InputPerToken: ppm(0.10), OutputPerToken: ppm(0.10)},
	"glm-4-plus":                 {InputPerToken: ppm(5.00), OutputPerToken: ppm(5.00)},
	"MiniMax-Text-01":            {InputPerToken: ppm(1.00), OutputPerToken: ppm(1.00)},
	"abab6.5s-chat":              {InputPerToken: ppm(1.00), OutputPerToken: ppm(1.00)},
	"qwen-plus":                  {InputPerToken: ppm(0.80), OutputPerToken: ppm(2.00)},
	"qwen-turbo":                 {InputPerToken: ppm(0.30), OutputPerToken: ppm(0.60)},
	"qwen-max":                   {InputPerToken: ppm(2.00), OutputPerToken: ppm(6.00)},
	"qwen-long":                  {InputPerToken: ppm(0.50), OutputPerToken: ppm(2.00)},
	"qwen-vl-plus":               {InputPerToken: ppm(0.80), OutputPerToken: ppm(2.00)},
}

// GetPricing looks up per-token pricing for a model name.
func GetPricing(model string) ModelPricing {
	if p, ok := defaultPricing[model]; ok {
		return p
	}
	lower := strings.ToLower(model)
	for k, v := range defaultPricing {
		if strings.ToLower(k) == lower {
			return v
		}
	}
	return ModelPricing{}
}

// Tracker records per-session token consumption and estimated cost.
type Tracker struct {
	mu       sync.Mutex
	sessions map[string]*SessionUsage
}

// SessionUsage accumulates token counts and cost for one session.
type SessionUsage struct {
	Model            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Requests         int
	EstimatedCostUSD float64
}

// NewTracker creates a new token usage tracker.
func NewTracker() *Tracker {
	return &Tracker{
		sessions: make(map[string]*SessionUsage),
	}
}

// Record adds a turn's token usage to the tracker.
func (t *Tracker) Record(sessionID, model string, u TokenUsage) {
	t.mu.Lock()
	defer t.mu.Unlock()

	su, ok := t.sessions[sessionID]
	if !ok {
		su = &SessionUsage{Model: model}
		t.sessions[sessionID] = su
	}

	su.PromptTokens += u.PromptTokens
	su.CompletionTokens += u.CompletionTokens
	su.TotalTokens += u.TotalTokens
	su.Requests++
	su.Model = model

	pricing := GetPricing(model)
	su.EstimatedCostUSD += float64(u.PromptTokens) * pricing.InputPerToken
	su.EstimatedCostUSD += float64(u.CompletionTokens) * pricing.OutputPerToken
}

// GetSession returns a copy of accumulated usage for sessionID.
func (t *Tracker) GetSession(sessionID string) *SessionUsage {
	t.mu.Lock()
	defer t.mu.Unlock()

	su, ok := t.sessions[sessionID]
	if !ok {
		return &SessionUsage{}
	}
	cp := *su
	return &cp
}

// Summary returns a human-readable usage summary across all sessions.
func (t *Tracker) Summary() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.sessions) == 0 {
		return "No usage recorded"
	}

	total := &SessionUsage{}
	for _, su := range t.sessions {
		total.PromptTokens += su.PromptTokens
		total.CompletionTokens += su.CompletionTokens
		total.TotalTokens += su.TotalTokens
		total.Requests += su.Requests
		total.EstimatedCostUSD += su.EstimatedCostUSD
	}

	return fmt.Sprintf("Total: %d tokens (%d prompt, %d completion) across %d requests, est. cost: $%.4f",
		total.TotalTokens, total.PromptTokens, total.CompletionTokens,
		total.Requests, total.EstimatedCostUSD)
}

// GetTotal returns aggregated usage across all sessions.
func (t *Tracker) GetTotal() *SessionUsage {
	t.mu.Lock()
	defer t.mu.Unlock()

	total := &SessionUsage{}
	for _, su := range t.sessions {
		total.PromptTokens += su.PromptTokens
		total.CompletionTokens += su.CompletionTokens
		total.TotalTokens += su.TotalTokens
		total.Requests += su.Requests
		total.EstimatedCostUSD += su.EstimatedCostUSD
	}
	return total
}
