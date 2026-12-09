package host

// activeModules builds the modules of the normal build, in start order. A module is added here
// when it moves to internal/modules (the first one is episodetags, refactor step S-08), e.g.
//
//	return []Module{episodetags.New(episodetags.Deps{Logger: deps.Logger, Bus: deps.Bus})}
func activeModules(deps Deps) []Module {
	return nil
}
