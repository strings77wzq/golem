package openai

import (
	"github.com/strings77wzq/golem/internal/client/llm"
)

func init() {
	llm.GlobalRegistry.Register("openai", func(cfg llm.ProviderConfig) llm.LLMProvider {
		var opts []Option
		if cfg.APIBase != "" {
			opts = append(opts, WithAPIBase(cfg.APIBase))
		}
		return New(cfg.APIKey, opts...)
	})

	// OpenAI-compatible vendors use the same adapter with different base URLs
	llm.GlobalRegistry.Register("deepseek", func(cfg llm.ProviderConfig) llm.LLMProvider {
		base := cfg.APIBase
		if base == "" {
			base = "https://api.deepseek.com"
		}
		return New(cfg.APIKey, WithAPIBase(base))
	})

	llm.GlobalRegistry.Register("moonshot", func(cfg llm.ProviderConfig) llm.LLMProvider {
		base := cfg.APIBase
		if base == "" {
			base = "https://api.moonshot.cn"
		}
		return New(cfg.APIKey, WithAPIBase(base))
	})

	llm.GlobalRegistry.Register("zhipu", func(cfg llm.ProviderConfig) llm.LLMProvider {
		base := cfg.APIBase
		if base == "" {
			base = "https://open.bigmodel.cn/api/paas"
		}
		return New(cfg.APIKey, WithAPIBase(base))
	})

	llm.GlobalRegistry.Register("minimax", func(cfg llm.ProviderConfig) llm.LLMProvider {
		base := cfg.APIBase
		if base == "" {
			base = "https://api.minimax.chat"
		}
		return New(cfg.APIKey, WithAPIBase(base))
	})

	llm.GlobalRegistry.Register("dashscope", func(cfg llm.ProviderConfig) llm.LLMProvider {
		base := cfg.APIBase
		if base == "" {
			base = "https://dashscope.aliyuncs.com/compatible-mode"
		}
		return New(cfg.APIKey, WithAPIBase(base))
	})

	llm.GlobalRegistry.Register("mimo", func(cfg llm.ProviderConfig) llm.LLMProvider {
		base := cfg.APIBase
		if base == "" {
			base = "https://api.xiaomimimo.com/v1"
		}
		return New(cfg.APIKey, WithAPIBase(base))
	})
}
