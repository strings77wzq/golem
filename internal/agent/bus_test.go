package agent

import (
	"sync"
	"testing"
	"time"
)

func TestPublishSubscribe(t *testing.T) {
	b := NewBus()
	defer b.Close()

	ch := b.Subscribe("test-topic")

	msg := InboundMessage{
		SessionID: "session1",
		Content:   "hello world",
		Role:      RoleUser,
	}

	b.Publish("test-topic", msg)

	select {
	case received := <-ch:
		if inbound, ok := received.(InboundMessage); ok {
			if inbound.SessionID != msg.SessionID || inbound.Content != msg.Content {
				t.Fatalf("expected %+v, got %+v", msg, inbound)
			}
		} else {
			t.Fatal("received message is not InboundMessage")
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timeout waiting for message")
	}
}

func TestMultipleSubscribers(t *testing.T) {
	b := NewBus()
	defer b.Close()

	ch1 := b.Subscribe("topic")
	ch2 := b.Subscribe("topic")
	ch3 := b.Subscribe("topic")

	msg := OutboundMessage{
		SessionID: "session1",
		Content:   "broadcast",
		Role:      RoleAssistant,
		Done:      true,
	}

	b.Publish("topic", msg)

	var wg sync.WaitGroup
	wg.Add(3)

	checkReceiver := func(ch <-chan interface{}, name string) {
		defer wg.Done()
		select {
		case received := <-ch:
			if outbound, ok := received.(OutboundMessage); ok {
				if outbound.Content != msg.Content {
					t.Errorf("%s: expected content %q, got %q", name, msg.Content, outbound.Content)
				}
			} else {
				t.Errorf("%s: received message is not OutboundMessage", name)
			}
		case <-time.After(1 * time.Second):
			t.Errorf("%s: timeout waiting for message", name)
		}
	}

	go checkReceiver(ch1, "sub1")
	go checkReceiver(ch2, "sub2")
	go checkReceiver(ch3, "sub3")

	wg.Wait()
}

func TestUnsubscribe(t *testing.T) {
	b := NewBus()
	defer b.Close()

	ch := b.Subscribe("topic")

	msg1 := "message1"
	b.Publish("topic", msg1)

	select {
	case received := <-ch:
		if str, ok := received.(string); ok {
			if str != msg1 {
				t.Fatalf("expected %q, got %q", msg1, str)
			}
		} else {
			t.Fatal("received message is not string")
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timeout waiting for message")
	}

	b.Unsubscribe("topic", ch)

	_, ok := <-ch
	if ok {
		t.Fatal("expected channel to be closed after unsubscribe")
	}

	msg2 := "message2"
	b.Publish("topic", msg2)

	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("received message on unsubscribed channel")
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestConcurrentPublish(t *testing.T) {
	b := NewBus()
	defer b.Close()

	ch := b.Subscribe("concurrent-topic")

	const numPublishers = 100
	var wg sync.WaitGroup
	wg.Add(numPublishers)

	for i := 0; i < numPublishers; i++ {
		go func(n int) {
			defer wg.Done()
			msg := InboundMessage{
				SessionID: "concurrent",
				Content:   string(rune('A' + n%26)),
				Role:      RoleUser,
			}
			b.Publish("concurrent-topic", msg)
		}(i)
	}

	wg.Wait()

	received := 0
	timeout := time.After(2 * time.Second)
	for received < numPublishers {
		select {
		case _, ok := <-ch:
			if !ok {
				t.Fatal("channel closed unexpectedly")
			}
			received++
		case <-timeout:
			t.Fatalf("timeout: received %d/%d messages", received, numPublishers)
		}
	}

	if received != numPublishers {
		t.Fatalf("expected %d messages, got %d", numPublishers, received)
	}
}

func TestClose(t *testing.T) {
	b := NewBus()

	ch1 := b.Subscribe("topic1")
	ch2 := b.Subscribe("topic2")
	ch3 := b.Subscribe("topic1")

	b.Close()

	_, ok1 := <-ch1
	if ok1 {
		t.Error("ch1 should be closed")
	}

	_, ok2 := <-ch2
	if ok2 {
		t.Error("ch2 should be closed")
	}

	_, ok3 := <-ch3
	if ok3 {
		t.Error("ch3 should be closed")
	}

	b.Publish("topic1", "should not panic")

	b.Close()
}

func TestDifferentTopics(t *testing.T) {
	b := NewBus()
	defer b.Close()

	chA := b.Subscribe("topicA")
	chB := b.Subscribe("topicB")

	msgA := "message for A"
	msgB := "message for B"

	b.Publish("topicA", msgA)
	b.Publish("topicB", msgB)

	select {
	case received := <-chA:
		if str, ok := received.(string); ok {
			if str != msgA {
				t.Fatalf("topicA: expected %q, got %q", msgA, str)
			}
		}
	case <-time.After(1 * time.Second):
		t.Fatal("topicA: timeout waiting for message")
	}

	select {
	case received := <-chB:
		if str, ok := received.(string); ok {
			if str != msgB {
				t.Fatalf("topicB: expected %q, got %q", msgB, str)
			}
		}
	case <-time.After(1 * time.Second):
		t.Fatal("topicB: timeout waiting for message")
	}

	select {
	case unexpected := <-chA:
		t.Fatalf("topicA should not receive message from topicB: %v", unexpected)
	case <-time.After(100 * time.Millisecond):
	}

	select {
	case unexpected := <-chB:
		t.Fatalf("topicB should not receive message from topicA: %v", unexpected)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestNonBlockingPublish(t *testing.T) {
	b := NewBus()
	defer b.Close()

	ch := b.Subscribe("topic")

	for i := 0; i < 100; i++ {
		b.Publish("topic", i)
	}

	done := make(chan bool)
	go func() {
		for i := 0; i < 100; i++ {
			b.Publish("topic", i+100)
		}
		done <- true
	}()

	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("publish blocked when channel was full")
	}

	received := 0
	timeout := time.After(100 * time.Millisecond)
drainLoop:
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				break drainLoop
			}
			received++
		case <-timeout:
			break drainLoop
		}
	}

	if received > 100 {
		t.Logf("received %d messages (some were dropped due to full buffer)", received)
	}
}

func TestDroppedCountTracking(t *testing.T) {
	b := NewBus()
	defer b.Close()

	ch := b.Subscribe("topic")

	if b.DroppedCount() != 0 {
		t.Errorf("expected 0 dropped initially, got %d", b.DroppedCount())
	}

	for i := 0; i < 110; i++ {
		b.Publish("topic", i)
	}

	dropped := b.DroppedCount()
	if dropped != 10 {
		t.Errorf("expected 10 dropped messages (buffer=100, published=110), got %d", dropped)
	}

	_ = ch // consumed by drain
}

func TestOnDroppedCallback(t *testing.T) {
	b := NewBus()
	defer b.Close()

	var callbackInvoked bool
	var droppedTopic string
	var totalDropped int
	b.SetOnDropped(func(topic string, count int) {
		callbackInvoked = true
		droppedTopic = topic
		totalDropped += count
	})

	ch := b.Subscribe("mytopic")

	// Fill the buffer (100) then overflow with 10 more
	for i := 0; i < 110; i++ {
		b.Publish("mytopic", i)
	}

	if !callbackInvoked {
		t.Error("expected OnDropped callback to be invoked")
	}
	if droppedTopic != "mytopic" {
		t.Errorf("expected topic 'mytopic', got %q", droppedTopic)
	}
	if totalDropped != 10 {
		t.Errorf("expected 10 total dropped, got %d", totalDropped)
	}

	_ = ch
}
