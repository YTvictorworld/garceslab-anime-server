package fillermanager

import "seanime/internal/api/filler"

// SetFillerAPIForTests replaces the filler API (the tests of package fillermanager_test).
func (fm *FillerManager) SetFillerAPIForTests(api filler.API) { fm.fillerApi = api }
