package events

import (
	"encoding/json"
	"os"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"sync"
	"sync/atomic"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
)

type WSEventManagerInterface interface {
	SendEvent(t string, payload interface{})
	SendEventTo(clientId string, t string, payload interface{}, noLog ...bool)
	GetClientIds() []string
	GetClientPlatform(clientId string) string
	SubscribeToClientEvents(id string) *ClientEventSubscriber
	SubscribeToClientNativePlayerEvents(id string) *ClientEventSubscriber
	SubscribeToClientVideoCoreEvents(id string) *ClientEventSubscriber
	SubscribeToClientMpvCoreEvents(id string) *ClientEventSubscriber
	SubscribeToClientNakamaEvents(id string) *ClientEventSubscriber
	SubscribeToClientPlaylistEvents(id string) *ClientEventSubscriber
	UnsubscribeFromClientEvents(id string)
}

type GlobalWSEventManagerWrapper struct {
	WSEventManager WSEventManagerInterface
}

// globalWSEventManager is the event sender of the last WSEventManager created. Garceslab Anime:
// it was a plain package variable that NewWSEventManager replaced while the AniList cache's
// background checks of an app created earlier read it (a new app in the same process: the mobile
// server started again, tests), a data race (#348). Read it with GlobalWSEventManager.
var globalWSEventManager atomic.Pointer[GlobalWSEventManagerWrapper]

// GlobalWSEventManager returns the event sender of the last WSEventManager created (nil before
// the first; its methods do nothing on nil).
func GlobalWSEventManager() *GlobalWSEventManagerWrapper { return globalWSEventManager.Load() }

// SetGlobalWSEventManager replaces the global event sender (NewWSEventManager; tests).
func SetGlobalWSEventManager(w *GlobalWSEventManagerWrapper) { globalWSEventManager.Store(w) }

func (w *GlobalWSEventManagerWrapper) SendEvent(t string, payload interface{}) {
	if w == nil || w.WSEventManager == nil {
		return
	}
	w.WSEventManager.SendEvent(t, payload)
}

func (w *GlobalWSEventManagerWrapper) SendEventTo(clientId string, t string, payload interface{}, noLog ...bool) {
	if w == nil || w.WSEventManager == nil {
		return
	}
	w.WSEventManager.SendEventTo(clientId, t, payload, noLog...)
}

func (w *GlobalWSEventManagerWrapper) GetClientIds() []string {
	if w == nil || w.WSEventManager == nil {
		return nil
	}
	return w.WSEventManager.GetClientIds()
}

type (
	// WSEventManager holds the websocket connection instance.
	// It is attached to the App instance, so it is available to other handlers.
	WSEventManager struct {
		Conns                              []*WSConn
		Logger                             *zerolog.Logger
		hasHadConnection                   bool
		testWriteTimeout                   time.Duration // tests only: shorter write deadline
		mu                                 sync.Mutex
		eventMu                            sync.RWMutex
		clientEventSubscribers             *result.Map[string, *ClientEventSubscriber]
		clientNativePlayerEventSubscribers *result.Map[string, *ClientEventSubscriber]
		clientVideoCoreEventSubscribers    *result.Map[string, *ClientEventSubscriber]
		clientMpvCoreEventSubscribers      *result.Map[string, *ClientEventSubscriber]
		nakamaEventSubscribers             *result.Map[string, *ClientEventSubscriber]
		playlistEventSubscribers           *result.Map[string, *ClientEventSubscriber]
	}

	ClientEventSubscriber struct {
		Channel chan *WebsocketClientEvent
		mu      sync.RWMutex
		closed  bool
	}

	WSConn struct {
		ID       string
		Platform string
		Conn     *websocket.Conn

		send     chan []byte   // queued messages, written in order by writeLoop
		stop     chan struct{} // closed when the connection is removed
		stopOnce sync.Once
		connMu   sync.Mutex // guards Conn and dropped
		dropped  bool       // dropped by the manager: its websocket must be closed
	}

	WSEvent struct {
		Type    string      `json:"type"`
		Payload interface{} `json:"payload"`
	}
)

// NewWSEventManager creates a new WSEventManager instance for App.
func NewWSEventManager(logger *zerolog.Logger) *WSEventManager {
	ret := &WSEventManager{
		Logger:                             logger,
		Conns:                              make([]*WSConn, 0),
		clientEventSubscribers:             result.NewMap[string, *ClientEventSubscriber](),
		clientNativePlayerEventSubscribers: result.NewMap[string, *ClientEventSubscriber](),
		clientVideoCoreEventSubscribers:    result.NewMap[string, *ClientEventSubscriber](),
		clientMpvCoreEventSubscribers:      result.NewMap[string, *ClientEventSubscriber](),
		nakamaEventSubscribers:             result.NewMap[string, *ClientEventSubscriber](),
		playlistEventSubscribers:           result.NewMap[string, *ClientEventSubscriber](),
	}
	SetGlobalWSEventManager(&GlobalWSEventManagerWrapper{
		WSEventManager: ret,
	})
	return ret
}

// ExitIfNoConnsAsDesktopSidecar monitors the websocket connection as a desktop sidecar.
// It checks for a connection every 5 seconds. If a connection is lost, it starts a countdown a waits for 15 seconds.
// If a connection is not established within 15 seconds, it will exit the app.
func (m *WSEventManager) ExitIfNoConnsAsDesktopSidecar() {
	go func() {
		defer util.HandlePanicInModuleThen("events/ExitIfNoConnsAsDesktopSidecar", func() {})

		m.Logger.Info().Msg("ws: Monitoring connection as desktop sidecar")
		// Create a ticker to check connection every 5 seconds
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		// Track connection loss time
		var connectionLostTime time.Time
		exitTimeout := 10 * time.Second

		for range ticker.C {
			// Check WebSocket connection status
			m.mu.Lock()
			noConns := len(m.Conns) == 0 && m.hasHadConnection
			m.mu.Unlock()
			if noConns {
				// If not connected and first detection of connection loss
				if connectionLostTime.IsZero() {
					m.Logger.Warn().Msg("ws: No connection detected. Starting countdown...")
					connectionLostTime = time.Now()
				}

				// Check if connection has been lost for more than 15 seconds
				if time.Since(connectionLostTime) > exitTimeout {
					m.Logger.Warn().Msg("ws: No connection detected for 10 seconds. Exiting...")
					os.Exit(1)
				}
			} else {
				// Connection is active, reset connection lost time
				connectionLostTime = time.Time{}
			}
		}
	}()
}

// Garceslab Anime: events reach each connection through its own queue and writer goroutine, so
// the manager lock is never held while writing to the network. A client that stops reading fills
// its queue (or makes a write time out) and is disconnected; before, one stuck client blocked
// every event and every connect and disconnect for everyone (#275).
const (
	// wsSendQueueSize is how many events can wait for one connection before it is dropped.
	wsSendQueueSize = 1024
	// wsWriteTimeout is how long one write to a connection may take before it is dropped.
	wsWriteTimeout = 10 * time.Second
)

// newWSConn returns a connection that queues events until its websocket is started.
func newWSConn(id string, platform string) *WSConn {
	return &WSConn{
		ID:       id,
		Platform: platform,
		send:     make(chan []byte, wsSendQueueSize),
		stop:     make(chan struct{}),
	}
}

// enqueue queues a message without blocking. It reports false when the queue is full.
func (c *WSConn) enqueue(msg []byte) bool {
	select {
	case c.send <- msg:
		return true
	default:
		return false
	}
}

// close stops the writer and, when the connection was dropped by the manager, closes the
// websocket too so the handler's read loop ends.
func (c *WSConn) close(closeSocket bool) {
	c.connMu.Lock()
	if closeSocket {
		c.dropped = true
	}
	ws := c.Conn
	c.connMu.Unlock()
	c.stopOnce.Do(func() {
		close(c.stop)
	})
	if closeSocket && ws != nil {
		_ = ws.Close()
	}
}

// writeLoop sends the queued messages in order until the connection is removed or a write fails.
func (m *WSEventManager) writeLoop(c *WSConn, ws *websocket.Conn) {
	defer util.HandlePanicInModuleThen("events/writeLoop", func() {})
	for {
		select {
		case <-c.stop:
			return
		case msg := <-c.send:
			if ws == nil {
				continue
			}
			_ = ws.SetWriteDeadline(time.Now().Add(m.writeTimeout()))
			if err := ws.WriteMessage(websocket.TextMessage, msg); err != nil {
				m.Logger.Debug().Str("id", c.ID).Err(err).Msg("ws: Write failed, dropping the connection")
				m.dropConn(c)
				return
			}
		}
	}
}

func (m *WSEventManager) writeTimeout() time.Duration {
	if m.testWriteTimeout > 0 {
		return m.testWriteTimeout
	}
	return wsWriteTimeout
}

// removeLocked takes c out of the connection list. The caller holds m.mu.
func (m *WSEventManager) removeLocked(c *WSConn) bool {
	for i, conn := range m.Conns {
		if conn == c {
			m.Conns = append(m.Conns[:i], m.Conns[i+1:]...)
			return true
		}
	}
	return false
}

// dropConn removes a connection that can't keep up and closes its websocket.
func (m *WSEventManager) dropConn(c *WSConn) {
	m.mu.Lock()
	m.removeLocked(c)
	m.mu.Unlock()
	c.close(true)
}

// RegisterConn adds a connection whose websocket is not open yet: events sent to it from now on
// wait in its queue, behind the optional first events, until StartConn. The /events handler
// registers before the upgrade so an event sent right after the client connects is not lost (#292).
func (m *WSEventManager) RegisterConn(id string, platform string, first ...WSEvent) *WSConn {
	c := newWSConn(id, platform)
	for _, event := range first {
		if msg, err := json.Marshal(event); err == nil {
			c.enqueue(msg)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hasHadConnection = true
	m.Conns = append(m.Conns, c)
	return c
}

// StartConn attaches the open websocket to a registered connection and starts sending its queue.
func (m *WSEventManager) StartConn(c *WSConn, conn *websocket.Conn) {
	c.connMu.Lock()
	c.Conn = conn
	dropped := c.dropped
	c.connMu.Unlock()
	if dropped {
		// Its queue overflowed before the websocket opened.
		if conn != nil {
			_ = conn.Close()
		}
		return
	}
	go m.writeLoop(c, conn)
}

// RemoveWSConn removes this exact connection (another one with the same id is left alone) and
// stops its writer. The websocket itself is closed by its owner.
func (m *WSEventManager) RemoveWSConn(c *WSConn) {
	if c == nil {
		return
	}
	m.mu.Lock()
	m.removeLocked(c)
	m.mu.Unlock()
	c.close(false)
}

func (m *WSEventManager) AddConn(id string, conn *websocket.Conn, platform ...string) {
	clientPlatform := ""
	if len(platform) > 0 {
		clientPlatform = platform[0]
	}

	// Garceslab Anime: the connection list changes under the lock the senders hold (it changed
	// without it, a data race with every event sent while a client connected or left).
	c := m.RegisterConn(id, clientPlatform)
	m.StartConn(c, conn)
}

func (m *WSEventManager) RemoveConn(id string) {
	m.mu.Lock()
	var removed *WSConn
	for _, conn := range m.Conns {
		if conn.ID == id {
			removed = conn
			break
		}
	}
	if removed != nil {
		m.removeLocked(removed)
	}
	m.mu.Unlock()
	if removed != nil {
		removed.close(false)
	}
}

// enqueueTo queues msg on every connection accepted by match, under the lock and without
// blocking, drops the connections whose queue is full and returns how many matched.
func (m *WSEventManager) enqueueTo(match func(*WSConn) bool, msg []byte) (matched int) {
	var dropped []*WSConn
	m.mu.Lock()
	for _, conn := range m.Conns {
		if !match(conn) {
			continue
		}
		matched++
		if !conn.enqueue(msg) {
			dropped = append(dropped, conn)
		}
	}
	for _, conn := range dropped {
		m.removeLocked(conn)
	}
	m.mu.Unlock()
	for _, conn := range dropped {
		m.Logger.Warn().Str("id", conn.ID).Msg("ws: Client is not reading its events, dropping the connection")
		conn.close(true)
	}
	return matched
}

func marshalWSEvent(t string, payload interface{}) ([]byte, bool) {
	msg, err := json.Marshal(WSEvent{
		Type:    t,
		Payload: payload,
	})
	if err != nil {
		// Note: NaN error coming from [progress_tracking.go]
		return nil, false
	}
	return msg, true
}

// SendEvent sends a websocket event to the client.
func (m *WSEventManager) SendEvent(t string, payload interface{}) {
	if t != PlaybackManagerProgressPlaybackState && payload == nil {
		m.Logger.Trace().Str("type", t).Msg("ws: Sending message")
	}

	msg, ok := marshalWSEvent(t, payload)
	if !ok {
		return
	}
	m.enqueueTo(func(*WSConn) bool { return true }, msg)
}

// SendEventTo sends a websocket event to the specified client.
func (m *WSEventManager) SendEventTo(clientId string, t string, payload interface{}, noLog ...bool) {
	msg, ok := marshalWSEvent(t, payload)
	if !ok {
		return
	}
	matched := m.enqueueTo(func(conn *WSConn) bool { return conn.ID == clientId }, msg)

	if matched > 0 && t != "pong" && (len(noLog) == 0 || !noLog[0]) {
		if e := m.Logger.Trace(); e.Enabled() {
			truncated := spew.Sprint(payload)
			if len(truncated) > 500 {
				truncated = truncated[:500] + "..."
			}
			e.Str("to", clientId).Str("type", t).Str("payload", truncated).Msg("ws: Sending message")
		}
	}
}

func (m *WSEventManager) SendStringTo(clientId string, s string) {
	m.enqueueTo(func(conn *WSConn) bool { return conn.ID == clientId }, []byte(s))
}

func (m *WSEventManager) GetClientIds() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	ret := make([]string, 0, len(m.Conns))
	for _, conn := range m.Conns {
		if conn == nil || conn.ID == "" {
			continue
		}
		ret = append(ret, conn.ID)
	}

	return ret
}

func (m *WSEventManager) GetClientPlatform(clientId string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, conn := range m.Conns {
		if conn == nil || conn.ID != clientId {
			continue
		}
		return conn.Platform
	}

	return ""
}

func (m *WSEventManager) OnClientEvent(event *WebsocketClientEvent) {
	m.eventMu.RLock()
	defer m.eventMu.RUnlock()

	onEvent := func(key string, subscriber *ClientEventSubscriber) bool {
		go func() {
			defer util.HandlePanicInModuleThen("events/OnClientEvent/clientNativePlayerEventSubscribers", func() {})
			subscriber.mu.RLock()
			defer subscriber.mu.RUnlock()
			if !subscriber.closed {
				select {
				case subscriber.Channel <- event:
				default:
					// Channel is blocked, skip sending
					m.Logger.Warn().Msgf("ws: Client event channel is blocked, event dropped, %v", subscriber)
				}
			}
		}()
		return true
	}

	switch event.Type {
	case NativePlayerEventType:
		m.clientNativePlayerEventSubscribers.Range(onEvent)
	case VideoCoreEventType:
		m.clientVideoCoreEventSubscribers.Range(onEvent)
	case MpvCoreEventType:
		m.clientMpvCoreEventSubscribers.Range(onEvent)
	case NakamaEventType:
		m.nakamaEventSubscribers.Range(onEvent)
	case PlaylistEvent:
		m.playlistEventSubscribers.Range(onEvent)
	default:
		m.clientEventSubscribers.Range(onEvent)
	}
}

func (m *WSEventManager) SubscribeToClientEvents(id string) *ClientEventSubscriber {
	subscriber := &ClientEventSubscriber{
		Channel: make(chan *WebsocketClientEvent, 900),
	}
	m.clientEventSubscribers.Set(id, subscriber)
	return subscriber
}

func (m *WSEventManager) SubscribeToClientNativePlayerEvents(id string) *ClientEventSubscriber {
	subscriber := &ClientEventSubscriber{
		Channel: make(chan *WebsocketClientEvent, 100),
	}
	m.clientNativePlayerEventSubscribers.Set(id, subscriber)
	return subscriber
}

func (m *WSEventManager) SubscribeToClientVideoCoreEvents(id string) *ClientEventSubscriber {
	subscriber := &ClientEventSubscriber{
		Channel: make(chan *WebsocketClientEvent, 100),
	}
	m.clientVideoCoreEventSubscribers.Set(id, subscriber)
	return subscriber
}

func (m *WSEventManager) SubscribeToClientMpvCoreEvents(id string) *ClientEventSubscriber {
	subscriber := &ClientEventSubscriber{
		Channel: make(chan *WebsocketClientEvent, 100),
	}
	m.clientMpvCoreEventSubscribers.Set(id, subscriber)
	return subscriber
}

func (m *WSEventManager) SubscribeToClientNakamaEvents(id string) *ClientEventSubscriber {
	subscriber := &ClientEventSubscriber{
		Channel: make(chan *WebsocketClientEvent, 100),
	}
	m.nakamaEventSubscribers.Set(id, subscriber)
	return subscriber
}

func (m *WSEventManager) SubscribeToClientPlaylistEvents(id string) *ClientEventSubscriber {
	subscriber := &ClientEventSubscriber{
		Channel: make(chan *WebsocketClientEvent, 100),
	}
	m.playlistEventSubscribers.Set(id, subscriber)
	return subscriber
}

func (m *WSEventManager) UnsubscribeFromClientEvents(id string) {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			m.Logger.Warn().Msg("ws: Failed to unsubscribe from client events")
		}
	}()
	maps := []*result.Map[string, *ClientEventSubscriber]{
		m.clientEventSubscribers,
		m.clientNativePlayerEventSubscribers,
		m.clientVideoCoreEventSubscribers,
		m.clientMpvCoreEventSubscribers,
		m.nakamaEventSubscribers,
		m.playlistEventSubscribers,
	}
	for _, subscribers := range maps {
		subscriber, ok := subscribers.Pop(id)
		if !ok {
			continue
		}
		subscriber.mu.Lock()
		subscriber.closed = true
		close(subscriber.Channel)
		subscriber.mu.Unlock()
		return
	}
}
