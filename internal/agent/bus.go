// Package agent implements the ReAct (Reason + Act) loop, context budget
// management, in-process pub/sub bus, and token usage accounting.
package agent

import (
	"sync"
	"sync/atomic"
)

// Role represents the role of a bus message participant.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
	RoleTool      Role = "tool"
	RoleProgress  Role = "progress"
)

// ProgressType indicates the type of progress event.
type ProgressType string

const (
	ProgressToolCall   ProgressType = "tool_call"
	ProgressToolResult ProgressType = "tool_result"
)

// InboundMessage represents a message coming into the agent.
type InboundMessage struct {
	SessionID string
	Content   string
	Role      Role
}

// TokenUsage tracks prompt and completion token consumption.
type TokenUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// OutboundMessage represents a message going out from the agent.
type OutboundMessage struct {
	SessionID    string
	Content      string
	Role         Role
	Done         bool
	TokenDelta   string
	Usage        *TokenUsage
	ProgressType ProgressType
	ToolName     string
}

// Bus defines the publish-subscribe interface decoupling the agent from I/O channels.
type Bus interface {
	Publish(topic string, msg interface{})
	Subscribe(topic string) <-chan interface{}
	Unsubscribe(topic string, ch <-chan interface{})
	DroppedCount() int64
	SetOnDropped(fn func(topic string, count int))
	Close()
}

type memBus struct {
	mu          sync.RWMutex
	subscribers map[string][]chan interface{}
	closed      bool
	dropped     atomic.Int64
	onDropped   func(topic string, count int)
}

// NewBus creates a new in-memory message bus.
func NewBus() Bus {
	return &memBus{
		subscribers: make(map[string][]chan interface{}),
	}
}

func (b *memBus) Publish(topic string, msg interface{}) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.closed {
		return
	}

	subs, ok := b.subscribers[topic]
	if !ok {
		return
	}

	var topicDropped int
	for _, ch := range subs {
		select {
		case ch <- msg:
		default:
			b.dropped.Add(1)
			topicDropped++
		}
	}

	if topicDropped > 0 && b.onDropped != nil {
		b.onDropped(topic, topicDropped)
	}
}

func (b *memBus) DroppedCount() int64 {
	return b.dropped.Load()
}

func (b *memBus) SetOnDropped(fn func(topic string, count int)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onDropped = fn
}

func (b *memBus) Subscribe(topic string) <-chan interface{} {
	b.mu.Lock()
	defer b.mu.Unlock()

	ch := make(chan interface{}, 100)
	b.subscribers[topic] = append(b.subscribers[topic], ch)
	return ch
}

func (b *memBus) Unsubscribe(topic string, ch <-chan interface{}) {
	b.mu.Lock()
	defer b.mu.Unlock()

	subs, ok := b.subscribers[topic]
	if !ok {
		return
	}

	for i, sub := range subs {
		if sub == ch {
			close(sub)
			b.subscribers[topic] = append(subs[:i], subs[i+1:]...)
			break
		}
	}
}

func (b *memBus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	b.closed = true
	for _, subs := range b.subscribers {
		for _, ch := range subs {
			close(ch)
		}
	}
	b.subscribers = make(map[string][]chan interface{})
}
