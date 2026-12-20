// Package eventbus is the in-process bus for events between modules ("tell without waiting").
//
// A module publishes an event on a Topic; any module that cares subscribes to it. The publisher
// doesn't know who listens. The bus is not a global: core.NewApp creates the server's bus (the
// extensions module's extension bank, built there, sends its change notices through it; refactor
// step S-18b (c)) and internal/host passes it to the modules and closes it on shutdown.
//
// The bus WebSocket events sent to the TV and the web (internal/events) and the plugin hooks
// (internal/modules/extensions/contracts/hook) are public contracts and stay as they are; this bus is only for events between
// modules inside the server.
//
// # Delivery rules
//
// These rules are the contract of the bus. Every one of them has a test in this package, and the
// tests run with -race (and -count=500 when the bus changes):
//
//   - Publishing never blocks. Each subscription has its own buffer. When the buffer is full,
//     the policy chosen when subscribing applies, and the lost event is counted (Dropped) and
//     logged. An event is never dropped silently:
//   - DropOldest: the oldest buffered event is dropped to make room for the new one. Logged as
//     a warning (the first drop and then every 100th).
//   - KeepLatest: the buffer holds one event, and a new event replaces the one that hasn't been
//     read. For state events ("the extensions changed"), where only the last one matters. The
//     replaced events are counted and logged at debug level.
//   - Who gets what: a subscription only receives the events published after Subscribe returned.
//     Publish hands the event to every subscription's buffer before it returns, so whatever the
//     publisher does next, the event is already there.
//   - Order: the events of one publisher on one topic arrive in the order they were published.
//     There is no order between different topics.
//   - Unsubscribing and publishing use the same lock: after Unsubscribe returns, nothing more
//     arrives, the channel is closed, and there is never a "send on closed channel". Unsubscribe
//     can be called more than once. Close closes every subscription the same way; on shutdown
//     internal/host closes the bus after stopping the modules (the reverse of the start order).
//   - Events are immutable data: structs of values (strings, numbers, IDs, small value structs),
//     never pointers to shared state, maps or slices that someone else keeps changing.
//   - To "reload when X changes", the subscriber reads the current snapshot of X when the event
//     arrives; the event doesn't carry the state. So losing an intermediate event never leaves
//     old data behind.
//
// See docs/architecture/overview.md ("Talking by events") for why there is one bus with written
// rules instead of each module using plain channels (the bugs of #72/#73).
package eventbus
