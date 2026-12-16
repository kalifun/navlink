package mqtt

import (
	"context"
	"time"
)

// DropReason explains an OnInboundDrop callback.
type DropReason int

const (
	// DropDiscarded: message was dropped (visualization under backpressure).
	DropDiscarded DropReason = iota
	// DropBackpressured: queue full; enqueue will block until space or stop.
	DropBackpressured
)

func (t *Transport) startDispatchLocked() {
	qsize := t.cfg.InboundQueueSize
	if qsize <= 0 {
		qsize = defaultInboundQueue
	}
	t.qsize = qsize
	dispatchCtx, cancel := context.WithCancel(context.Background())
	t.dispatchCtx = dispatchCtx
	t.dispatchCancel = cancel
	t.connLatest = make(map[string]inbound)
	t.connWake = make(chan struct{}, 1)
	t.topicQ = make(chan inbound, qsize)
	t.shards = make(map[string]*agvShard)

	t.dispatchWG.Go(func() { t.runConnectionCoalesce(dispatchCtx) })
	t.dispatchWG.Go(func() { t.runQueue(dispatchCtx, t.topicQ) })
}

func (t *Transport) runQueue(ctx context.Context, ch <-chan inbound) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			t.dispatchOne(ctx, msg)
		}
	}
}

// runConnectionCoalesce delivers at most one pending connection per AGV;
// newer connection states overwrite older ones still waiting (latest wins).
func (t *Transport) runConnectionCoalesce(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.connWake:
			for {
				msg, ok := t.takeConn()
				if !ok {
					break
				}
				t.dispatchOne(ctx, msg)
			}
		}
	}
}

func (t *Transport) dispatchOne(ctx context.Context, msg inbound) {
	err := msg.handler(ctx, msg.topic, msg.payload, msg.receivedAt)
	if err == nil {
		return
	}
	t.mu.RLock()
	h := t.cfg.OnHandlerError
	t.mu.RUnlock()
	if h != nil {
		h(msg.topic, err)
	}
}

func (t *Transport) takeConn() (inbound, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, v := range t.connLatest {
		delete(t.connLatest, k)
		return v, true
	}
	return inbound{}, false
}

func (t *Transport) enqueueConnection(key string, msg inbound) {
	if key == "" {
		key = msg.topic
	}
	t.mu.Lock()
	if t.connLatest == nil {
		t.mu.Unlock()
		return
	}
	t.connLatest[key] = msg
	wake := t.connWake
	t.mu.Unlock()
	if wake == nil {
		return
	}
	select {
	case wake <- struct{}{}:
	default:
	}
}

// agvShard is one vehicle's ordered state/visualization/factsheet queue.
// done is closed by ReleaseInbound; the data channel is left open so a
// concurrent send cannot panic.
type agvShard struct {
	ch   chan inbound
	done chan struct{}
}

// ReleaseInbound stops this vehicle's inbound worker and drops anything still
// queued for it, including a connection update that has not been dispatched.
// The next message starts a new worker. Unknown keys are a no-op.
func (t *Transport) ReleaseInbound(manufacturer, serial string) {
	key := manufacturer + "/" + serial
	t.mu.Lock()
	var sh *agvShard
	if t.shards != nil {
		sh = t.shards[key]
		delete(t.shards, key)
	}
	if t.connLatest != nil {
		delete(t.connLatest, key)
	}
	t.mu.Unlock()
	if sh != nil {
		close(sh.done)
	}
}

func (t *Transport) agvShard(key string) *agvShard {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.shards == nil || t.dispatchCtx == nil {
		return nil
	}
	if sh, ok := t.shards[key]; ok {
		return sh
	}
	sh := &agvShard{
		ch:   make(chan inbound, t.qsize),
		done: make(chan struct{}),
	}
	t.shards[key] = sh
	ctx := t.dispatchCtx
	t.dispatchWG.Go(func() { t.runShard(ctx, sh) })
	return sh
}

// runShard delivers one AGV. A closed done wins over a queued payload so
// ReleaseInbound drops what was still waiting.
func (t *Transport) runShard(ctx context.Context, sh *agvShard) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-sh.done:
			return
		case msg, ok := <-sh.ch:
			if !ok {
				return
			}
			select {
			case <-sh.done:
				return
			case <-ctx.Done():
				return
			default:
				t.dispatchOne(ctx, msg)
			}
		}
	}
}

func (t *Transport) enqueue(topic string, payload []byte, handler Handler) {
	msg := inbound{
		topic:      topic,
		payload:    payload,
		handler:    handler,
		receivedAt: time.Now().UTC(),
	}

	lane, key := classifyInbound(topic)
	switch lane {
	case laneConnection:
		t.enqueueConnection(key, msg)
	case laneAGV:
		t.enqueueAGV(key, msg, droppableTopic(topic))
	default:
		t.enqueueTopic(msg)
	}
}

func (t *Transport) enqueueAGV(key string, msg inbound, droppable bool) {
	sh := t.agvShard(key)
	if sh == nil {
		return
	}
	select {
	case sh.ch <- msg:
		return
	case <-sh.done:
		return
	default:
	}

	t.mu.RLock()
	drop := t.cfg.OnInboundDrop
	stop := ctxDone(t.dispatchCtx)
	t.mu.RUnlock()

	reason := DropBackpressured
	if droppable {
		reason = DropDiscarded
	}
	if drop != nil {
		drop(msg.topic, reason)
	}
	if reason == DropDiscarded {
		return
	}
	select {
	case sh.ch <- msg:
	case <-sh.done:
	case <-stop:
	}
}

func (t *Transport) enqueueTopic(msg inbound) {
	t.mu.RLock()
	ch := t.topicQ
	drop := t.cfg.OnInboundDrop
	stop := ctxDone(t.dispatchCtx)
	t.mu.RUnlock()
	if ch == nil {
		return
	}
	select {
	case ch <- msg:
		return
	default:
	}
	if drop != nil {
		drop(msg.topic, DropBackpressured)
	}
	select {
	case ch <- msg:
	case <-stop:
	}
}

func ctxDone(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return ctx.Done()
}
