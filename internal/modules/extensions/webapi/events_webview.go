package webapi

import "seanime/internal/events"

// clientEventDispatcher is the websocket event manager's side that passes a client's event to
// its listeners.
type clientEventDispatcher interface {
	OnClientEvent(event *events.WebsocketClientEvent)
}

// ClientEvents returns the handler of the events the clients send over the event websocket (the
// plugins' UI and the web views listen to them through the websocket event manager). The system
// module's websocket calls it (refactor step S-19 (b) moved it here from
// internal/handlers/events_webview.go, where it was the handlers' HandleClientEvents).
func ClientEvents(ws events.WSEventManagerInterface) func(event *events.WebsocketClientEvent) {
	dispatcher, _ := ws.(clientEventDispatcher)
	return func(event *events.WebsocketClientEvent) {

		//h.App.Logger.Debug().Msgf("ws: message received: %+v", event)

		if dispatcher != nil {
			dispatcher.OnClientEvent(event)
		}
	}
}
