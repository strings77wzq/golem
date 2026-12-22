package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

// TokenBudget tracks token allocation ratios across system, tools, and history.
type TokenBudget struct {
	TotalTokens  int
	SystemRatio  float64
	ToolsRatio   float64
	HistoryRatio float64

	SystemTokens  int
	ToolsTokens   int
	HistoryTokens int
}

// Compute recalculates token allocations from ratios.
func (b *TokenBudget) Compute() {
	b.SystemTokens = int(float64(b.TotalTokens) * b.SystemRatio)
	b.ToolsTokens = int(float64(b.TotalTokens) * b.ToolsRatio)
	b.HistoryTokens = int(float64(b.TotalTokens) * b.HistoryRatio)
}

func (b *TokenBudget) String() string {
	return fmt.Sprintf("total=%d system=%d(%.0f%%) tools=%d(%.0f%%) history=%d(%.0f%%)",
		b.TotalTokens,
		b.SystemTokens, b.SystemRatio*100,
		b.ToolsTokens, b.ToolsRatio*100,
		b.HistoryTokens, b.HistoryRatio*100)
}

// WithSystemRatio sets the system ratio and recomputes allocations.
func (b *TokenBudget) WithSystemRatio(r float64) *TokenBudget {
	b.SystemRatio = r
	b.Compute()
	return b
}

// WithToolsRatio sets the tools ratio and recomputes allocations.
func (b *TokenBudget) WithToolsRatio(r float64) *TokenBudget {
	b.ToolsRatio = r
	b.Compute()
	return b
}

// WithHistoryRatio sets the history ratio and recomputes allocations.
func (b *TokenBudget) WithHistoryRatio(r float64) *TokenBudget {
	b.HistoryRatio = r
	b.Compute()
	return b
}

// Compressor shrinks conversation history to fit within a token budget while
// preserving tool-call / tool-result batches atomically.
type Compressor struct {
	MaxToolOutput     int
	KeepRecent        int
	TruncateThreshold int
}

// NewCompressor creates a compressor with default thresholds.
func NewCompressor() *Compressor {
	return &Compressor{
		MaxToolOutput:     2000,
		KeepRecent:        4,
		TruncateThreshold: 1000,
	}
}

// NewCompressorWithConfig creates a compressor with custom output limits.
func NewCompressorWithConfig(maxToolOutput, truncateThreshold int) *Compressor {
	return &Compressor{
		MaxToolOutput:     maxToolOutput,
		KeepRecent:        4,
		TruncateThreshold: truncateThreshold,
	}
}

// Compress returns messages fitted within budget.
func (c *Compressor) Compress(messages []llm.Message, budget int, tokenFunc func(llm.Message) int) []llm.Message {
	if len(messages) == 0 {
		return nil
	}

	total := 0
	for _, msg := range messages {
		total += tokenFunc(msg)
	}
	if total <= budget {
		return messages
	}

	keepCount := min(c.KeepRecent, len(messages))
	recent := messages[len(messages)-keepCount:]
	old := messages[:len(messages)-keepCount]

	compressed := c.truncateToolOutputs(old, tokenFunc)
	return c.fitToBudget(compressed, recent, budget, tokenFunc)
}

func (c *Compressor) truncateToolOutputs(messages []llm.Message, tokenFunc func(llm.Message) int) []llm.Message {
	result := make([]llm.Message, len(messages))
	for i, msg := range messages {
		if msg.Role == llm.RoleTool && tokenFunc(msg) > c.TruncateThreshold {
			msg.Content = c.truncateContent(msg.Content, c.MaxToolOutput)
		}
		result[i] = msg
	}
	return result
}

func (c *Compressor) truncateContent(content string, maxTokens int) string {
	maxChars := maxTokens * 4
	if len(content) <= maxChars {
		return content
	}
	truncated := content[:maxChars]
	if idx := strings.LastIndex(truncated, "\n"); idx > maxChars/2 {
		truncated = truncated[:idx]
	}
	return truncated + fmt.Sprintf("\n... [truncated, %d tokens remaining]", maxTokens)
}

type toolBatch struct {
	assistantIdx int
	toolIndices  []int
	totalTokens  int
}

func (c *Compressor) identifyToolBatches(messages []llm.Message, tokenFunc func(llm.Message) int) []toolBatch {
	var batches []toolBatch
	toolCallIDs := make(map[string]int)
	for i, msg := range messages {
		if msg.Role == llm.RoleTool && msg.ToolCallID != "" {
			toolCallIDs[msg.ToolCallID] = i
		}
	}

	for i, msg := range messages {
		if msg.Role != llm.RoleAssistant || len(msg.ToolCalls) == 0 {
			continue
		}
		batch := toolBatch{assistantIdx: i, totalTokens: tokenFunc(msg)}
		for _, tc := range msg.ToolCalls {
			if idx, ok := toolCallIDs[tc.ID]; ok {
				batch.toolIndices = append(batch.toolIndices, idx)
				batch.totalTokens += tokenFunc(messages[idx])
			}
		}
		if len(batch.toolIndices) > 0 {
			batches = append(batches, batch)
		}
	}
	return batches
}

func isInBatch(idx int, batches []toolBatch) (int, bool) {
	for bi, batch := range batches {
		if batch.assistantIdx == idx {
			return bi, true
		}
		for _, ti := range batch.toolIndices {
			if ti == idx {
				return bi, true
			}
		}
	}
	return -1, false
}

func (c *Compressor) fitToBudget(compressed, recent []llm.Message, budget int, tokenFunc func(llm.Message) int) []llm.Message {
	result := make([]llm.Message, 0, len(recent))
	result = append(result, recent...)
	used := 0
	for _, msg := range recent {
		used += tokenFunc(msg)
	}

	recentStart := len(compressed)
	if len(recent) > 0 && len(compressed) > 0 {
		lastRecent := recent[0]
		for i := len(compressed) - 1; i >= 0; i-- {
			if compressed[i].Content == lastRecent.Content && compressed[i].Role == lastRecent.Role {
				recentStart = i
				break
			}
		}
	}

	batches := c.identifyToolBatches(compressed, tokenFunc)
	includedBatches := make(map[int]bool)
	for bi, batch := range batches {
		for _, idx := range batch.toolIndices {
			if idx >= recentStart {
				includedBatches[bi] = true
				break
			}
		}
	}

	droppedToolCallIDs := make(map[string]bool)
	for bi, batch := range batches {
		if includedBatches[bi] {
			continue
		}
		batchTokens := tokenFunc(compressed[batch.assistantIdx])
		for _, ti := range batch.toolIndices {
			batchTokens += tokenFunc(compressed[ti])
		}
		if used+batchTokens > budget {
			for _, tc := range compressed[batch.assistantIdx].ToolCalls {
				droppedToolCallIDs[tc.ID] = true
			}
		}
	}

	if len(droppedToolCallIDs) > 0 {
		filtered := make([]llm.Message, 0, len(result))
		usedDelta := 0
		for _, msg := range result {
			if msg.Role == llm.RoleTool && droppedToolCallIDs[msg.ToolCallID] {
				usedDelta -= tokenFunc(msg)
				continue
			}
			filtered = append(filtered, msg)
		}
		result = filtered
		used += usedDelta
	}

	assistantToolCallIDs := make(map[string]bool)
	for _, msg := range result {
		if msg.Role == llm.RoleAssistant {
			for _, tc := range msg.ToolCalls {
				assistantToolCallIDs[tc.ID] = true
			}
		}
	}
	filtered2 := make([]llm.Message, 0, len(result))
	for _, msg := range result {
		if msg.Role == llm.RoleTool && msg.ToolCallID != "" && !assistantToolCallIDs[msg.ToolCallID] {
			continue
		}
		filtered2 = append(filtered2, msg)
	}
	result = filtered2

	for i := len(compressed) - 1; i >= 0; i-- {
		if i >= recentStart {
			continue
		}
		msg := compressed[i]
		if batchIdx, inBatch := isInBatch(i, batches); inBatch {
			batch := batches[batchIdx]
			if includedBatches[batchIdx] {
				continue
			}
			if used+batch.totalTokens <= budget {
				result = append([]llm.Message{compressed[batch.assistantIdx]}, result...)
				used += tokenFunc(compressed[batch.assistantIdx])
				for _, ti := range batch.toolIndices {
					result = append([]llm.Message{compressed[ti]}, result...)
					used += tokenFunc(compressed[ti])
				}
			} else {
				summary := c.makeSummary(compressed[batch.assistantIdx])
				summaryTokens := tokenFunc(llm.Message{Role: llm.RoleAssistant, Content: summary})
				if used+summaryTokens <= budget {
					result = append([]llm.Message{{Role: llm.RoleAssistant, Content: summary}}, result...)
					used += summaryTokens
				}
			}
			includedBatches[batchIdx] = true
			continue
		}

		msgTokens := tokenFunc(msg)
		if used+msgTokens > budget {
			summary := c.makeSummary(msg)
			summaryTokens := tokenFunc(llm.Message{Role: llm.RoleAssistant, Content: summary})
			if used+summaryTokens <= budget {
				result = append([]llm.Message{{Role: llm.RoleAssistant, Content: summary}}, result...)
				used += summaryTokens
			}
			continue
		}
		result = append([]llm.Message{msg}, result...)
		used += msgTokens
	}

	return result
}

func (c *Compressor) makeSummary(msg llm.Message) string {
	content := msg.Content
	if len(content) > 200 {
		content = content[:200] + "..."
	}
	return fmt.Sprintf("[%s: %s]", string(msg.Role), content)
}

// ContextManager builds the bounded LLM message slice for each request.
type ContextManager struct {
	budget     *TokenBudget
	builder    *PromptBuilder
	compressor *Compressor
	tokenFunc  func(llm.Message) int
}

// ContextManagerConfig configures ContextManager.
type ContextManagerConfig struct {
	TotalTokens        int
	SystemRatio        float64
	ToolsRatio         float64
	HistoryRatio       float64
	BaseSystemPrompt   string
	MaxToolOutput      int
	SummarizeThreshold int
}

// DefaultContextConfig returns default ContextManager settings.
func DefaultContextConfig() ContextManagerConfig {
	return ContextManagerConfig{
		TotalTokens:        8192,
		SystemRatio:        0.2,
		ToolsRatio:         0.3,
		HistoryRatio:       0.5,
		MaxToolOutput:      2000,
		SummarizeThreshold: 10,
	}
}

// NewContextManager creates a ContextManager with sensible ratio defaults.
func NewContextManager(totalTokens int, baseSystemPrompt string) *ContextManager {
	budget := &TokenBudget{
		TotalTokens:  totalTokens,
		SystemRatio:  0.2,
		ToolsRatio:   0.3,
		HistoryRatio: 0.5,
	}
	budget.Compute()

	return &ContextManager{
		budget:     budget,
		builder:    NewPromptBuilder(baseSystemPrompt),
		compressor: NewCompressor(),
		tokenFunc:  DefaultTokenEstimator,
	}
}

// NewContextManagerWithConfig creates a ContextManager from explicit config.
func NewContextManagerWithConfig(cfg ContextManagerConfig) *ContextManager {
	budget := &TokenBudget{
		TotalTokens:  cfg.TotalTokens,
		SystemRatio:  cfg.SystemRatio,
		ToolsRatio:   cfg.ToolsRatio,
		HistoryRatio: cfg.HistoryRatio,
	}
	budget.Compute()

	return &ContextManager{
		budget:     budget,
		builder:    NewPromptBuilder(cfg.BaseSystemPrompt),
		compressor: NewCompressorWithConfig(cfg.MaxToolOutput, cfg.SummarizeThreshold),
		tokenFunc:  DefaultTokenEstimator,
	}
}

// BuildContext builds the bounded message list ready for an LLM chat call.
func (m *ContextManager) BuildContext(sess *store.Session, toolDefs []tool.ToolDefinition, extraPrompt string) []llm.Message {
	messages := sess.GetMessages()
	if len(messages) == 0 {
		return nil
	}

	var systemMsg *llm.Message
	history := messages
	if messages[0].Role == llm.RoleSystem {
		systemMsg = &messages[0]
		history = messages[1:]
	}

	systemPrompt := m.builder.Build(systemMsg, toolDefs, extraPrompt)
	systemTokens := m.tokenFunc(llm.Message{Role: llm.RoleSystem, Content: systemPrompt})

	historyBudget := m.budget.HistoryTokens
	if systemTokens < m.budget.SystemTokens {
		historyBudget += m.budget.SystemTokens - systemTokens
	}

	compressed := m.compressor.Compress(history, historyBudget, m.tokenFunc)

	result := make([]llm.Message, 0, 1+len(compressed))
	result = append(result, llm.Message{
		Role:    llm.RoleSystem,
		Content: systemPrompt,
	})
	result = append(result, compressed...)
	return result
}

func (m *ContextManager) Budget() *TokenBudget     { return m.budget }
func (m *ContextManager) Builder() *PromptBuilder  { return m.builder }
func (m *ContextManager) SetToolSummary(s string)  { m.builder.SetToolSummary(s) }
func (m *ContextManager) SetSkillPrompts(p string) { m.builder.SetSkillPrompts(p) }
func (m *ContextManager) SetContextHints(h string) { m.builder.SetContextHints(h) }

func (m *ContextManager) BudgetReport(messages []llm.Message) string {
	total := 0
	for _, msg := range messages {
		total += m.tokenFunc(msg)
	}
	return fmt.Sprintf("tokens: %d/%d (%.0f%% used)", total, m.budget.TotalTokens, float64(total)/float64(m.budget.TotalTokens)*100)
}

// DefaultTokenEstimator estimates token count using ~4 chars/token for ASCII and ~2 for CJK.
func DefaultTokenEstimator(msg llm.Message) int {
	var cjkCount, asciiCount int
	for _, r := range msg.Content {
		if isCJKRune(r) {
			cjkCount++
		} else {
			asciiCount++
		}
	}
	return (cjkCount+1)/2 + (asciiCount+3)/4 + len(msg.ToolCalls)*50
}

func isCJKRune(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x3040 && r <= 0x309F) ||
		(r >= 0x30A0 && r <= 0x30FF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0x1100 && r <= 0x11FF)
}

// FormatToolSummary renders tool definitions into a concise prompt block.
func FormatToolSummary(toolDefs []tool.ToolDefinition) string {
	if len(toolDefs) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("Available tools:\n")
	for _, td := range toolDefs {
		sb.WriteString(fmt.Sprintf("- %s: %s\n", td.Name, td.Description))
	}
	return sb.String()
}

// PromptBuilder assembles the dynamic system prompt.
type PromptBuilder struct {
	basePrompt   string
	toolSummary  string
	skillPrompts string
	contextHints *string
}

// NewPromptBuilder creates a PromptBuilder with basePrompt.
func NewPromptBuilder(basePrompt string) *PromptBuilder {
	return &PromptBuilder{basePrompt: basePrompt}
}

// Build assembles the complete system prompt.
func (pb *PromptBuilder) Build(systemMsg *llm.Message, toolDefs []tool.ToolDefinition, extraPrompt string) string {
	var sb strings.Builder

	base := pb.basePrompt
	if systemMsg != nil && systemMsg.Content != "" {
		base = systemMsg.Content
	}
	if base != "" {
		sb.WriteString(base)
		sb.WriteString("\n\n")
	}

	toolSummary := pb.toolSummary
	if toolSummary == "" && len(toolDefs) > 0 {
		toolSummary = FormatToolSummary(toolDefs)
	}
	if toolSummary != "" {
		sb.WriteString(toolSummary)
		sb.WriteString("\n")
	}

	if pb.skillPrompts != "" {
		sb.WriteString(pb.skillPrompts)
		sb.WriteString("\n")
	}

	hints := ""
	if pb.contextHints != nil {
		hints = *pb.contextHints
	} else {
		hints = pb.defaultHints()
	}
	if hints != "" {
		sb.WriteString(hints)
		sb.WriteString("\n")
	}

	if extraPrompt != "" {
		sb.WriteString(extraPrompt)
		sb.WriteString("\n")
	}

	return strings.TrimSpace(sb.String())
}

func (pb *PromptBuilder) SetToolSummary(summary string)  { pb.toolSummary = summary }
func (pb *PromptBuilder) SetSkillPrompts(prompts string) { pb.skillPrompts = prompts }
func (pb *PromptBuilder) SetContextHints(hints string)   { pb.contextHints = &hints }

func (pb *PromptBuilder) defaultHints() string {
	return fmt.Sprintf("Current time: %s", time.Now().Format("2006-01-02 15:04 MST"))
}

// Compactor uses an LLM (or simple fallback) to summarize old messages when over budget.
type Compactor struct {
	provider llm.LLMProvider
	model    string
}

// NewCompactor creates a Compactor backed by provider and model.
func NewCompactor(provider llm.LLMProvider, model string) *Compactor {
	return &Compactor{provider: provider, model: model}
}

// Compact summarizes older messages while keeping recent context intact.
func (c *Compactor) Compact(ctx context.Context, sess *store.Session, tokenBudget int) (string, error) {
	messages := sess.GetMessages()
	if len(messages) <= 2 {
		return "session is already minimal, nothing to compact", nil
	}

	totalChars := 0
	for _, msg := range messages {
		totalChars += len(msg.Content)
	}
	if totalChars/4 < tokenBudget {
		return "session is already minimal, nothing to compact", nil
	}

	var systemMsg llm.Message
	rest := messages
	if messages[0].Role == llm.RoleSystem {
		systemMsg = messages[0]
		rest = messages[1:]
	}
	keepRecent := 4
	if keepRecent >= len(rest) {
		keepRecent = max(1, len(rest)/2)
	}
	old := rest[:len(rest)-keepRecent]
	recent := rest[len(rest)-keepRecent:]

	if len(old) == 0 {
		return "session is already minimal, nothing to compact", nil
	}

	var summary string
	if c.provider != nil {
		var err error
		summary, err = c.summarize(ctx, old)
		if err != nil {
			summary = c.simpleSummary(old)
		}
	} else {
		summary = c.simpleSummary(old)
	}

	sess.Clear()
	if systemMsg.Content != "" {
		sess.AddMessage(systemMsg)
	}
	sess.AddMessage(llm.Message{
		Role:    llm.RoleUser,
		Content: fmt.Sprintf("[System: Previous conversation summary]\n%s\n[End summary]", summary),
	})
	sess.AddMessage(llm.Message{
		Role:    llm.RoleAssistant,
		Content: "Understood. I have the context from the previous conversation summary. How can I help?",
	})
	for _, msg := range recent {
		sess.AddMessage(msg)
	}

	return fmt.Sprintf("compacted: summarized %d old messages, kept %d recent", len(old), len(recent)), nil
}

func (c *Compactor) summarize(ctx context.Context, messages []llm.Message) (string, error) {
	resp, err := c.provider.Chat(ctx, []llm.Message{
		{Role: llm.RoleUser, Content: c.buildSummaryPrompt(messages)},
	}, nil, c.model, nil)
	if err != nil {
		return "", fmt.Errorf("LLM summarization failed: %w", err)
	}
	return resp.Content, nil
}

func (c *Compactor) buildSummaryPrompt(messages []llm.Message) string {
	var sb strings.Builder
	sb.WriteString("Summarize the following conversation concisely, preserving key facts, decisions, and context:\n\n")
	for _, msg := range messages {
		switch msg.Role {
		case llm.RoleUser:
			sb.WriteString(fmt.Sprintf("User: %s\n", msg.Content))
		case llm.RoleAssistant:
			if msg.Content != "" {
				sb.WriteString(fmt.Sprintf("Assistant: %s\n", msg.Content))
			}
		case llm.RoleTool:
			content := msg.Content
			if len(content) > 200 {
				content = content[:200] + "..."
			}
			sb.WriteString(fmt.Sprintf("Tool: %s\n", content))
		}
	}
	sb.WriteString("\nProvide a concise summary that captures the essential information.")
	return sb.String()
}

func (c *Compactor) simpleSummary(messages []llm.Message) string {
	var sb strings.Builder
	sb.WriteString("Key points from the conversation:\n")
	for _, msg := range messages {
		switch msg.Role {
		case llm.RoleUser:
			content := msg.Content
			if len(content) > 100 {
				content = content[:100] + "..."
			}
			sb.WriteString(fmt.Sprintf("- User asked: %s\n", content))
		case llm.RoleAssistant:
			if msg.Content != "" {
				content := msg.Content
				if len(content) > 100 {
					content = content[:100] + "..."
				}
				sb.WriteString(fmt.Sprintf("- Assistant: %s\n", content))
			}
			if len(msg.ToolCalls) > 0 {
				toolNames := make([]string, len(msg.ToolCalls))
				for i, tc := range msg.ToolCalls {
					toolNames[i] = tc.Name
				}
				sb.WriteString(fmt.Sprintf("- Assistant used tools: %s\n", strings.Join(toolNames, ", ")))
			}
		case llm.RoleTool:
			content := msg.Content
			if len(content) > 100 {
				content = content[:100] + "..."
			}
			sb.WriteString(fmt.Sprintf("- Tool result: %s\n", content))
		}
	}
	return sb.String()
}
