package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

type cdpEnvelope struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpRPCError    `json:"error,omitempty"`
}

type cdpRPCError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

func (e *cdpRPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("CDP error (%d): %s", e.Code, e.Message)
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

// CDPEventHandler handles asynchronous Chrome DevTools Protocol events outside the WebSocket read loop.
type CDPEventHandler func(method, sessionID string, params json.RawMessage)

type cdpClient struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	nextID    atomic.Int64
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[int64]chan cdpReply

	handlerMu     sync.RWMutex
	onOrderedEv   CDPEventHandler
	onConcurrent  CDPEventHandler
	orderedCh     chan cdpEnvelope
	concurrentSem chan struct{}
	wg            sync.WaitGroup
	closeOnce     sync.Once
}

func dialCDP(ctx context.Context, wsURL string) (*cdpClient, error) {
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("dial CDP websocket: %w", err)
	}
	// Crucial: coder/websocket defaults to 32 KiB reads; raise to MaxCDPReadBytes (16 MiB) for screenshots & AX trees.
	conn.SetReadLimit(MaxCDPReadBytes)

	loopCtx, cancel := context.WithCancel(context.Background())
	c := &cdpClient{
		conn:          conn,
		ctx:           loopCtx,
		cancel:        cancel,
		pending:       map[int64]chan cdpReply{},
		orderedCh:     make(chan cdpEnvelope, 256),
		concurrentSem: make(chan struct{}, 16),
	}
	c.wg.Add(2)
	go c.readLoop()
	go c.orderedEventLoop()
	return c, nil
}

func (c *cdpClient) SetEventHandlers(ordered, concurrent CDPEventHandler) {
	c.handlerMu.Lock()
	c.onOrderedEv = ordered
	c.onConcurrent = concurrent
	c.handlerMu.Unlock()
}

func (c *cdpClient) Call(ctx context.Context, sessionID, method string, params any, out any) error {
	if c == nil {
		return errors.New("CDP client not connected")
	}
	id := c.nextID.Add(1)
	ch := make(chan cdpReply, 1)

	c.pendingMu.Lock()
	if c.ctx.Err() != nil {
		c.pendingMu.Unlock()
		return errors.New("CDP connection closed")
	}
	c.pending[id] = ch
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	req := map[string]any{
		"id":     id,
		"method": method,
	}
	if sessionID != "" {
		req["sessionId"] = sessionID
	}
	if params != nil {
		req["params"] = params
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return err
	}

	c.writeMu.Lock()
	werr := c.conn.Write(ctx, websocket.MessageText, payload)
	c.writeMu.Unlock()
	if werr != nil {
		return fmt.Errorf("CDP write %s: %w", method, werr)
	}

	select {
	case rep := <-ch:
		if rep.err != nil {
			return rep.err
		}
		if out != nil && len(rep.result) > 0 {
			if uerr := json.Unmarshal(rep.result, out); uerr != nil {
				return fmt.Errorf("CDP decode %s: %w", method, uerr)
			}
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: %v", ErrBrowserTimeout, ctx.Err())
	case <-c.ctx.Done():
		return errors.New("CDP connection closed")
	}
}

func (c *cdpClient) Close() error {
	if c == nil {
		return nil
	}
	var err error
	c.closeOnce.Do(func() {
		c.cancel()
		err = c.conn.Close(websocket.StatusNormalClosure, "closing")
		c.failAllPending(errors.New("CDP connection closed"))
	})
	c.wg.Wait()
	return err
}

func (c *cdpClient) failAllPending(err error) {
	c.pendingMu.Lock()
	for id, ch := range c.pending {
		select {
		case ch <- cdpReply{err: err}:
		default:
		}
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
}

func (c *cdpClient) readLoop() {
	defer c.wg.Done()
	defer c.cancel()
	defer close(c.orderedCh)

	for {
		_, data, err := c.conn.Read(c.ctx)
		if err != nil {
			c.failAllPending(err)
			return
		}
		var env cdpEnvelope
		if uerr := json.Unmarshal(data, &env); uerr != nil {
			continue
		}
		if env.ID != 0 {
			c.pendingMu.Lock()
			ch := c.pending[env.ID]
			delete(c.pending, env.ID)
			c.pendingMu.Unlock()
			if ch != nil {
				var repErr error
				if env.Error != nil {
					repErr = env.Error
				}
				ch <- cdpReply{result: env.Result, err: repErr}
			}
			continue
		}

		// Dispatch events completely outside readLoop to eliminate Fetch.requestPaused <-> Call deadlocks.
		switch env.Method {
		case "Fetch.requestPaused", "Page.javascriptDialogOpening", "Page.fileChooserOpened":
			c.dispatchConcurrent(env)
		default:
			select {
			case c.orderedCh <- env:
			case <-c.ctx.Done():
				return
			default:
				// Drop oldest non-critical telemetry if saturated rather than wedging readLoop.
			}
		}
	}
}

func (c *cdpClient) orderedEventLoop() {
	defer c.wg.Done()
	for env := range c.orderedCh {
		c.handlerMu.RLock()
		fn := c.onOrderedEv
		c.handlerMu.RUnlock()
		if fn != nil {
			fn(env.Method, env.SessionID, env.Params)
		}
	}
}

func (c *cdpClient) dispatchConcurrent(env cdpEnvelope) {
	c.handlerMu.RLock()
	fn := c.onConcurrent
	c.handlerMu.RUnlock()
	if fn == nil {
		return
	}
	select {
	case c.concurrentSem <- struct{}{}:
	case <-c.ctx.Done():
		return
	}
	c.wg.Add(1)
	go func() {
		defer func() {
			<-c.concurrentSem
			c.wg.Done()
		}()
		fn(env.Method, env.SessionID, env.Params)
	}()
}
