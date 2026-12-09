// Package httpx has the HTTP helpers every module's webapi shares: the JSON shape of the API's
// answers and the status code of an error. It holds no business rules and knows no module.
//
// The shape is the one internal/handlers uses today (SeaResponse in handlers/response.go,
// RespondWithData and RespondWithError in handlers/routes.go), so a handler that moves to a
// module answers exactly as before; a test in internal/handlers keeps the two identical until
// the old helpers are gone. Moving internal/util/http here is a later step.
package httpx
