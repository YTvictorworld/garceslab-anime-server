// Package httpx has the HTTP helpers every module's webapi shares: the JSON shape of the API's
// answers and the status code of an error. It holds no business rules and knows no module.
//
// The shape is the one internal/handlers used (SeaResponse in handlers/response.go,
// RespondWithData and RespondWithError in handlers/routes.go), so the handlers that moved to the
// modules answer exactly as before; refactor step S-19 (b) deleted the old helpers with
// internal/handlers once every route used these. Moving internal/util/http here is a later step.
package httpx
