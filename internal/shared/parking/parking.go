package parking

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"
)

// Code is the "code" of the answer of a parked route, so the web and the TV app can tell a
// parked feature from a real failure.
const Code = "feature_parked"

// ErrParked is what the switched-off implementation of a parked feature returns. Feature errors
// wrap it: errors.Is(Error("Discord rich presence"), ErrParked) is true.
var ErrParked = errors.New("this feature is parked in Garceslab Anime")

// Error returns ErrParked with the feature's name in the message, e.g.
// "Discord rich presence: this feature is parked in Garceslab Anime".
func Error(feature string) error {
	return fmt.Errorf("%s: %w", feature, ErrParked)
}

// Response is the body of a parked route's answer. "error" is where the web and the TV app
// already read the message of a failed call; "code" is always Code.
type Response struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// Respond answers 501 Not Implemented with {"error": "<feature>: this feature is parked in
// Garceslab Anime", "code": "feature_parked"}. Every route of a parked feature answers this, so
// the route and its generated types stay while the feature is switched off.
func Respond(c echo.Context, feature string) error {
	return c.JSON(http.StatusNotImplemented, Response{Error: Error(feature).Error(), Code: Code})
}
