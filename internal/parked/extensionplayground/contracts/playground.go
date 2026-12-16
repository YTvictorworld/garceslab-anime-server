// Package contracts is what a future extension playground must offer (the feature is parked, see
// ../README.md): the Playground interface and the request and answer of its route, with the same
// names and JSON, so the generated TypeScript types (RunPlaygroundCodeParams,
// RunPlaygroundCodeResponse) don't change.
package contracts

import (
	"context"
	extension "seanime/internal/modules/extensions/contracts"
)

// Playground runs the code of an extension being written (manga, online streaming or anime
// torrent provider) against real data, and returns its logs and the value it returned.
type Playground interface {
	Run(ctx context.Context, params *RunPlaygroundCodeParams) (*RunPlaygroundCodeResponse, error)
}

type (
	RunPlaygroundCodeResponse struct {
		Logs  string `json:"logs"`
		Value string `json:"value"`
	}

	RunPlaygroundCodeParams struct {
		Type     extension.Type         `json:"type"`
		Language extension.Language     `json:"language"`
		Code     string                 `json:"code"`
		Inputs   map[string]interface{} `json:"inputs"`
		Function string                 `json:"function"`
	}
)
