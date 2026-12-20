package webapi

import (
	"seanime/internal/events"

	"github.com/goccy/go-json"
	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
)

// webSocketEventHandler creates a new websocket handler for real-time event communication
func (h *Handler) webSocketEventHandler(c echo.Context) error {
	// The access checks (the upgrade and failed-login rate limits, the server password and the
	// page's origin) are the security module's (refactor step S-19 (b)); they answer the request
	// themselves when they refuse it.
	if handled, err := h.Security.GuardWebsocket(c); handled {
		return err
	}

	contextClientId := h.Security.ContextClientID(c)

	requestUpgrader := websocket.Upgrader{CheckOrigin: h.Security.WebsocketOriginPermitted}

	// Get connection ID from query parameter
	id := contextClientId
	if id == "" {
		id = "0"
	}
	platform := h.Security.ContextClientPlatform(c)

	// Garceslab Anime: register the connection before the upgrade answer reaches the client, with
	// its identity event queued first. It was added after the upgrade, so an event sent right
	// after the client connected could be lost (#292). Events wait in the queue until the
	// websocket is open.
	h.Profiles.TagWebsocketProfile(c, id) // profiles-hook: route per-profile events to this connection
	conn := h.App.WSEventManager().RegisterConn(id, platform, events.WSEvent{
		Type: events.ClientIdentity,
		Payload: map[string]string{
			"clientId": id,
			"proof":    h.Security.ClientIdentityProof(id),
			"platform": platform,
		},
	})

	if h.beforeWebsocketUpgradeHook != nil {
		h.beforeWebsocketUpgradeHook(id)
	}

	ws, err := requestUpgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		h.App.WSEventManager().RemoveWSConn(conn)
		// The registered connection counted as open: another connection of this client that
		// closed meanwhile left its viewer session to this one (#294 review). Start the
		// disconnect grace now if no other connection of the client is open.
		h.viewerWebsocketDisconnected(id)
		return err
	}
	defer ws.Close()
	if h.afterWebsocketUpgradeHook != nil {
		h.afterWebsocketUpgradeHook(id)
	}

	h.App.WSEventManager().StartConn(conn, ws)
	h.viewerWebsocketConnected(id) // profiles-hook (phase 2): cancel a pending disconnect release
	h.App.Logger().Debug().Str("id", id).Str("platform", platform).Msg("ws: Client connected")

	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure) {
				h.App.Logger().Debug().Str("id", id).Msg("ws: Client disconnected")
			} else {
				h.App.Logger().Debug().Str("id", id).Msg("ws: Client disconnection")
			}
			h.App.WSEventManager().RemoveWSConn(conn)
			h.viewerWebsocketDisconnected(id) // profiles-hook (phase 2): start the disconnect grace
			break
		}

		event, err := UnmarshalWebsocketClientEvent(msg)
		if err != nil {
			h.App.Logger().Error().Err(err).Msg("ws: Failed to unmarshal message sent from webview")
			continue
		}

		event.ClientID = id
		event.Payload = addClientIdToPayload(event.Payload, id)

		// Handle ping messages
		if event.Type == "ping" {
			timestamp := int64(0)
			if payload, ok := event.Payload.(map[string]interface{}); ok {
				if ts, ok := payload["timestamp"]; ok {
					if tsFloat, ok := ts.(float64); ok {
						timestamp = int64(tsFloat)
					} else if tsInt, ok := ts.(int64); ok {
						timestamp = tsInt
					}
				}
			}

			// Send pong response back to the same client
			h.App.WSEventManager().SendEventTo(id, "pong", map[string]int64{"timestamp": timestamp})
			continue // Skip further processing for ping messages
		}

		// Handle main-tab-claim messages by broadcasting to all clients
		if event.Type == "main-tab-claim" {
			h.App.WSEventManager().SendEvent("main-tab-claim", event.Payload)
			continue
		}

		h.handleClientEvent(event)

		// h.App.Logger().Debug().Msgf("ws: message received: %+v", msg)

		// // Echo the message back
		// if err = ws.WriteMessage(messageType, msg); err != nil {
		// 	h.App.Logger().Err(err).Msg("ws: Failed to send message")
		// 	break
		// }
	}

	return nil
}

func UnmarshalWebsocketClientEvent(msg []byte) (*events.WebsocketClientEvent, error) {
	var event events.WebsocketClientEvent
	if err := json.Unmarshal(msg, &event); err != nil {
		return nil, err
	}
	return &event, nil
}

func addClientIdToPayload(value interface{}, clientID string) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, nested := range typed {
			if key == "clientId" {
				typed[key] = clientID
				continue
			}
			typed[key] = addClientIdToPayload(nested, clientID)
		}
		return typed
	case []interface{}:
		for index, nested := range typed {
			typed[index] = addClientIdToPayload(nested, clientID)
		}
		return typed
	default:
		return value
	}
}
