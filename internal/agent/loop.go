package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/log"
	"github.com/strings77wzq/golem/internal/store"
	"github.com/strings77wzq/golem/internal/tool"
)

func (a *Agent) handleMessage(ctx context.Context, msg InboundMessage) {
	_, _, err := a.processMessage(ctx, msg, false, false, nil, func(out OutboundMessage) {
		a.bus.Publish(TopicOutbound, out)
	})
	if err != nil {
		a.logger.WithContext(ctx).Error("failed to process message", "error", err, "session_id", msg.SessionID)
	}
}

// HandleMessage executes a single synchronous agent turn and returns the final text.
func (a *Agent) HandleMessage(ctx context.Context, sessionID string, message string) (string, error) {
	resp, _, err := a.processMessage(ctx, InboundMessage{
		SessionID: sessionID,
		Content:   message,
		Role:      RoleUser,
	}, false, false, nil, nil)
	return resp, err
}

// HandleMessageWithEvents executes a synchronous turn while emitting structured
// progress and tool events to emit.
func (a *Agent) HandleMessageWithEvents(ctx context.Context, sessionID string, message string, emit func(OutboundMessage)) (string, error) {
	resp, _, err := a.processMessage(ctx, InboundMessage{
		SessionID: sessionID,
		Content:   message,
		Role:      RoleUser,
	}, false, true, nil, emit)
	return resp, err
}

// HandleMessageStream streams final-turn response tokens into tokens and always closes it.
func (a *Agent) HandleMessageStream(ctx context.Context, sessionID string, message string, tokens chan<- string) error {
	defer close(tokens)
	streamed := false
	content, _, err := a.processMessage(ctx, InboundMessage{
		SessionID: sessionID,
		Content:   message,
		Role:      RoleUser,
	}, true, false, func(token string) {
		streamed = true
		tokens <- token
	}, nil)
	// Deliver non-streamed fallback replies (such as after a tool-call turn) as one chunk.
	if err == nil && !streamed && content != "" {
		tokens <- content
	}
	return err
}

// HandleMessageStreamWithProgress streams tokens and forwards progress events to progress.
func (a *Agent) HandleMessageStreamWithProgress(ctx context.Context, sessionID string, message string, tokens chan<- string, progress chan<- OutboundMessage) error {
	defer close(tokens)
	streamed := false

	emitFunc := func(out OutboundMessage) {
		if out.Role == RoleProgress {
			select {
			case progress <- out:
			default:
			}
		} else if out.TokenDelta != "" {
			streamed = true
			tokens <- out.TokenDelta
		}
	}

	content, _, err := a.processMessage(ctx, InboundMessage{
		SessionID: sessionID,
		Content:   message,
		Role:      RoleUser,
	}, true, true, func(token string) {
		streamed = true
		tokens <- token
	}, emitFunc)

	if err == nil && !streamed && content != "" {
		tokens <- content
	}
	return err
}

// HandleCompact summarizes old messages in the session using the configured compactor
// or falls back to deterministic truncation summary.
func (a *Agent) HandleCompact(ctx context.Context, sessionID string) (string, error) {
	sess, found := a.sessionStore.Get(sessionID)
	if !found {
		return "no active session to compact", nil
	}

	if a.compactor != nil {
		budget := a.config.Agents.Defaults.MaxTokens * 8 / 10
		if budget <= 0 {
			budget = 8192 * 8 / 10
		}
		result, err := a.compactor.Compact(ctx, sess, budget)
		if err != nil {
			a.logger.WithContext(ctx).Error("compactor failed, falling back to truncation", "error", err)
		} else {
			if err := a.sessionStore.Save(sess); err != nil {
				a.logger.WithContext(ctx).Error("failed to save compacted session", "error", err)
			}
			return result, nil
		}
	}

	messages := sess.GetMessages()
	if len(messages) <= 2 {
		return "session is already minimal, nothing to compact", nil
	}

	beforeCount := len(messages)
	beforeTokens := 0
	for _, msg := range messages {
		beforeTokens += DefaultTokenEstimator(msg)
	}

	var systemMsg llm.Message
	var recent, old []llm.Message

	rest := messages
	if messages[0].Role == llm.RoleSystem {
		systemMsg = messages[0]
		rest = messages[1:]
	}
	keepRecent := min(4, len(rest))
	old = rest[:len(rest)-keepRecent]
	recent = rest[len(rest)-keepRecent:]

	if len(old) == 0 {
		return "session is already minimal, nothing to compact", nil
	}

	summary := a.summarizeMessages(old)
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

	if err := a.sessionStore.Save(sess); err != nil {
		a.logger.WithContext(ctx).Error("failed to save compacted session", "error", err)
	}

	return fmt.Sprintf("compacted: %d messages → %d messages (saved ~%d tokens)", beforeCount, sess.MessageCount(), beforeTokens/2), nil
}

func (a *Agent) summarizeMessages(messages []llm.Message) string {
	var sb strings.Builder
	sb.WriteString("Key points from the conversation:\n")

	for _, msg := range messages {
		switch msg.Role {
		case llm.RoleUser:
			content := msg.Content
			if len(content) > 200 {
				content = content[:200] + "..."
			}
			sb.WriteString(fmt.Sprintf("- User asked: %s\n", content))
		case llm.RoleAssistant:
			if msg.Content != "" {
				content := msg.Content
				if len(content) > 200 {
					content = content[:200] + "..."
				}
				sb.WriteString(fmt.Sprintf("- Assistant responded: %s\n", content))
			} else if len(msg.ToolCalls) > 0 {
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

// HandleFork forks originalSessionID up to upToIndex and appends newMessage.
func (a *Agent) HandleFork(_ context.Context, originalSessionID string, upToIndex int, newMessage string) (string, error) {
	sess, found := a.sessionStore.Get(originalSessionID)
	if !found {
		return "", fmt.Errorf("session %q not found", originalSessionID)
	}

	forked := sess.Fork(upToIndex, llm.Message{
		Role:    llm.RoleUser,
		Content: newMessage,
	})

	if err := a.sessionStore.Save(forked); err != nil {
		return "", fmt.Errorf("saving forked session: %w", err)
	}
	return forked.ID, nil
}

func (a *Agent) initSession(ctx context.Context, msg InboundMessage) (*store.Session, error) {
	sess, found := a.sessionStore.Get(msg.SessionID)
	if !found {
		sess = store.NewSession(msg.SessionID)
		if err := a.sessionStore.Save(sess); err != nil {
			a.logger.WithContext(ctx).Error("failed to save new session", "error", err)
			return nil, fmt.Errorf("failed to create session: %w", err)
		}
	}

	if len(sess.GetMessages()) == 0 && a.systemPrompt != "" {
		sess.AddMessage(llm.Message{
			Role:    llm.RoleSystem,
			Content: a.systemPrompt,
		})
	}

	sess.AddMessage(llm.Message{
		Role:    llm.RoleUser,
		Content: msg.Content,
	})

	return sess, nil
}

func (a *Agent) preProcess(ctx context.Context, sess *store.Session) {
	if a.compactor == nil {
		return
	}
	budget := a.config.Agents.Defaults.MaxTokens * 8 / 10
	if budget <= 0 {
		budget = 8192 * 8 / 10
	}
	if result, err := a.compactor.Compact(ctx, sess, budget); err == nil && strings.HasPrefix(result, "compacted") {
		a.logger.WithContext(ctx).Info("auto-compacted session", "result", result)
	}
}

func (a *Agent) processMessage(
	ctx context.Context,
	msg InboundMessage,
	streamFinal bool,
	emitToolTrace bool,
	onToken func(string),
	emit func(OutboundMessage),
) (string, *TokenUsage, error) {
	if log.TraceIDFromContext(ctx) == "" {
		ctx = log.WithTraceID(ctx, log.NewTraceID())
	}

	sess, err := a.initSession(ctx, msg)
	if err != nil {
		a.emitError(msg.SessionID, "failed to create session", emit)
		return "", nil, err
	}

	a.preProcess(ctx, sess)

	model := a.config.Agents.Defaults.ModelName
	toolDefs := a.toolRegistry.ListDefinitions()

	return a.reactLoop(ctx, msg, sess, model, toolDefs, streamFinal, emitToolTrace, onToken, emit)
}

func (a *Agent) resolveModelAlias(model string) string {
	if a.config == nil {
		return model
	}
	if entry, err := a.config.FindModel(model); err == nil && strings.Contains(entry.Model, "/") {
		return entry.Model
	}
	return model
}

func (a *Agent) resolveProvider(model string) (llm.LLMProvider, string, error) {
	resolved := a.resolveModelAlias(model)
	fallbacks := make([]string, 0, len(a.config.Agents.Defaults.FallbackModels))
	for _, fb := range a.config.Agents.Defaults.FallbackModels {
		fallbacks = append(fallbacks, a.resolveModelAlias(fb))
	}

	provider, modelName, _, err := a.providerFactory.GetProviderForModelWithFallback(resolved, fallbacks)
	if err != nil {
		return nil, "", fmt.Errorf("resolve provider: %w", err)
	}
	return provider, modelName, nil
}

func (a *Agent) reactLoop(
	ctx context.Context,
	msg InboundMessage,
	sess *store.Session,
	model string,
	toolDefs []tool.ToolDefinition,
	streamFinal bool,
	emitToolTrace bool,
	onToken func(string),
	emit func(OutboundMessage),
) (string, *TokenUsage, error) {
	for i := 0; i < a.maxToolIterations; i++ {
		contextMsgs := a.contextManager.BuildContext(sess, toolDefs, "")

		provider, modelName, err := a.resolveProvider(model)
		if err != nil {
			a.emitError(msg.SessionID, fmt.Sprintf("provider error: %v", err), emit)
			return "", nil, err
		}

		resp, streamed, err := a.invokeProvider(ctx, provider, contextMsgs, toolDefs, modelName, streamFinal, onToken, msg.SessionID, emit)
		if err != nil {
			a.emitError(msg.SessionID, fmt.Sprintf("LLM error: %v", err), emit)
			return "", nil, err
		}

		if len(resp.ToolCalls) == 0 {
			sess.AddMessage(llm.Message{
				Role:    llm.RoleAssistant,
				Content: resp.Content,
			})
			if err := a.sessionStore.Save(sess); err != nil {
				a.logger.WithContext(ctx).Error("failed to save session", "error", err)
			}

			tokenUsage := &TokenUsage{
				PromptTokens:     resp.Usage.PromptTokens,
				CompletionTokens: resp.Usage.CompletionTokens,
				TotalTokens:      resp.Usage.TotalTokens,
			}

			if a.tracker != nil {
				a.tracker.Record(msg.SessionID, modelName, *tokenUsage)
			}

			if emit != nil {
				finalContent := resp.Content
				if streamed {
					finalContent = ""
				}
				emit(OutboundMessage{
					SessionID: msg.SessionID,
					Content:   finalContent,
					Role:      RoleAssistant,
					Done:      true,
					Usage:     tokenUsage,
				})
			}

			return resp.Content, tokenUsage, nil
		}

		sess.AddMessage(llm.Message{
			Role:      llm.RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		if emitToolTrace && emit != nil {
			for _, tc := range resp.ToolCalls {
				emit(OutboundMessage{
					SessionID:    msg.SessionID,
					Role:         RoleProgress,
					ProgressType: ProgressToolCall,
					ToolName:     tc.Name,
				})
			}
		}

		toolEmit := emit
		if emitToolTrace {
			toolEmit = nil
		}
		a.runToolExecution(ctx, resp, sess, msg, toolEmit)

		if emitToolTrace && emit != nil {
			msgs := sess.GetMessages()
			startIdx := max(0, len(msgs)-len(resp.ToolCalls))
			for idx, tc := range resp.ToolCalls {
				if startIdx+idx < len(msgs) && msgs[startIdx+idx].Role == llm.RoleTool {
					emit(OutboundMessage{
						SessionID: msg.SessionID,
						Role:      RoleTool,
						ToolName:  tc.Name,
						Content:   msgs[startIdx+idx].Content,
					})
				}
			}
		}

		if err := a.sessionStore.Save(sess); err != nil {
			a.logger.WithContext(ctx).Error("failed to save session", "error", err)
		}
	}

	if emit != nil {
		emit(OutboundMessage{
			SessionID: msg.SessionID,
			Content:   "max tool iterations reached",
			Role:      RoleAssistant,
			Done:      true,
		})
	}

	return "max tool iterations reached", nil, nil
}

func (a *Agent) executeTools(ctx context.Context, resp *llm.LLMResponse) ([]*tool.ToolResult, []error) {
	results := make([]*tool.ToolResult, len(resp.ToolCalls))
	errs := make([]error, len(resp.ToolCalls))
	ctxLog := a.logger.WithContext(ctx)

	var wg errgroup.Group
	for i, tc := range resp.ToolCalls {
		i, tc := i, tc
		wg.Go(func() error {
			toolStart := time.Now()
			t, found := a.toolRegistry.Get(tc.Name)
			if !found {
				errs[i] = fmt.Errorf("tool %q not found", tc.Name)
				log.LogToolCall(ctxLog, tc.Name, time.Since(toolStart), errs[i])
				return nil
			}

			result, err := t.Execute(ctx, tc.Arguments)
			log.LogToolCall(ctxLog, tc.Name, time.Since(toolStart), err)
			results[i] = result
			errs[i] = err
			return nil
		})
	}

	_ = wg.Wait()
	return results, errs
}

func (a *Agent) runToolExecution(ctx context.Context, resp *llm.LLMResponse, sess *store.Session, msg InboundMessage, emit func(OutboundMessage)) {
	if len(resp.ToolCalls) == 0 {
		return
	}
	results, errs := a.executeTools(ctx, resp)
	a.processToolResults(sess, resp, results, errs, msg.SessionID, emit)
}

func (a *Agent) processToolResults(sess *store.Session, resp *llm.LLMResponse, results []*tool.ToolResult, errs []error, sessionID string, emit func(OutboundMessage)) {
	for i, tc := range resp.ToolCalls {
		if errs[i] != nil {
			errMsg := a.buildToolErrorMessage(tc, errs[i])
			sess.AddMessage(llm.Message{
				Role:       llm.RoleTool,
				Content:    errMsg,
				ToolCallID: tc.ID,
			})
			continue
		}

		result := results[i]
		if result == nil {
			continue
		}

		sess.AddMessage(llm.Message{
			Role:       llm.RoleTool,
			Content:    result.ForLLM,
			ToolCallID: tc.ID,
		})

		if result.ForUser != "" && !result.Silent && emit != nil {
			emit(OutboundMessage{
				SessionID: sessionID,
				Content:   result.ForUser,
				Role:      RoleTool,
				ToolName:  tc.Name,
				Done:      false,
			})
		}
	}
}

func (a *Agent) invokeProvider(
	ctx context.Context,
	provider llm.LLMProvider,
	messages []llm.Message,
	toolDefs []tool.ToolDefinition,
	modelName string,
	streamFinal bool,
	onToken func(string),
	sessionID string,
	emit func(OutboundMessage),
) (*llm.LLMResponse, bool, error) {
	sp, ok := provider.(llm.StreamingProvider)
	// Streaming is disabled when tools are present because mid-stream tool call
	// JSON arguments must be buffered completely before execution.
	canStream := ok && streamFinal && len(toolDefs) == 0
	if !canStream {
		resp, err := provider.Chat(ctx, messages, toolDefs, modelName, nil)
		return resp, false, err
	}
	resp, err := sp.ChatStream(ctx, messages, toolDefs, modelName, nil, a.wrapTokenEmitter(sessionID, emit, onToken))
	return resp, err == nil, err
}

func (a *Agent) wrapTokenEmitter(sessionID string, emit func(OutboundMessage), onToken func(string)) func(string) {
	return func(token string) {
		if onToken != nil {
			onToken(token)
		}
		if emit != nil {
			emit(OutboundMessage{
				SessionID:  sessionID,
				Content:    token,
				Role:       RoleAssistant,
				Done:       false,
				TokenDelta: token,
			})
		}
	}
}

func (a *Agent) emitError(sessionID, errMsg string, emit func(OutboundMessage)) {
	if emit == nil {
		return
	}
	emit(OutboundMessage{
		SessionID: sessionID,
		Content:   errMsg,
		Role:      RoleAssistant,
		Done:      true,
	})
}

func (a *Agent) buildToolErrorMessage(tc llm.ToolCall, err error) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[Tool Error] %s failed\n", tc.Name))

	errStr := err.Error()
	sb.WriteString(fmt.Sprintf("Error: %s\n", errStr))

	if tc.Arguments != nil {
		if argsJSON, marshalErr := json.Marshal(tc.Arguments); marshalErr == nil {
			sb.WriteString(fmt.Sprintf("Arguments: %s\n", string(argsJSON)))
		}
	}

	sb.WriteString("\nSuggested actions:\n")
	errLower := strings.ToLower(errStr)
	switch {
	case strings.Contains(errLower, "not found"):
		var available []string
		for _, t := range a.toolRegistry.ListTools() {
			available = append(available, t.Name())
		}
		if len(available) > 0 {
			sb.WriteString(fmt.Sprintf("- Available tools: %s\n", strings.Join(available, ", ")))
		}
		sb.WriteString("- Try a different tool that can accomplish the same goal\n")
	case strings.Contains(errLower, "connection") || strings.Contains(errLower, "timeout"):
		sb.WriteString("- This may be a temporary issue, try again\n")
		sb.WriteString("- Or try a different approach to accomplish the goal\n")
	case strings.Contains(errLower, "permission") || strings.Contains(errLower, "denied"):
		sb.WriteString("- You don't have permission for this operation\n")
		sb.WriteString("- Try a different tool or ask the user for help\n")
	case strings.Contains(errLower, "sql") || strings.Contains(errLower, "query"):
		sb.WriteString("- Check the SQL syntax\n")
		sb.WriteString("- Make sure the table/column names are correct\n")
	default:
		sb.WriteString("- Try again with different arguments\n")
		sb.WriteString("- Or try a different approach\n")
	}

	return sb.String()
}
