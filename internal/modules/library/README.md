# Library module

The library is what each profile keeps about what it watches: the watch history and "continue
watching" (continuity), the progress of an episode written to the profile's list, and the lists
themselves. Refactor step S-17c moves it here in phases (issue #217).

- `module.go`: the wiring (only `internal/host` imports it).
