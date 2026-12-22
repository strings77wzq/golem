package ollama

import (
	"github.com/strings77wzq/golem/internal/client/llm"
)

func init() {
	llm.GlobalRegistry.Register("ollama", func(cfg llm.ProviderConfig) llm.LLMProvider {
		var opts []Option
		if cfg.APIBase != "" {
			opts = append(opts, WithAPIBase(cfg.APIBase))
		}
		return New(opts...)
	})
}
