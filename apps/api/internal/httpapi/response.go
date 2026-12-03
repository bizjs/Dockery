package httpapi

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"
)

type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func Success(c *echo.Context, data any) error {
	return c.JSON(http.StatusOK, envelope{Message: "ok", Data: data})
}

type Error struct {
	status int
	body   envelope
	cause  error
}

func NewError(status, code int, message string) *Error {
	return &Error{status: status, body: envelope{Code: code, Message: message}}
}

func (e *Error) Error() string { return e.body.Message }
func (e *Error) Unwrap() error { return e.cause }

func (e *Error) WithCause(cause error) *Error {
	result := *e
	result.cause = cause
	return &result
}

func (e *Error) WithMessage(message string) *Error {
	result := *e
	result.body.Message = message
	return &result
}

var (
	ErrBadRequest   = NewError(http.StatusBadRequest, 40000, "bad request")
	ErrUnauthorized = NewError(http.StatusUnauthorized, 40100, "unauthorized")
	ErrForbidden    = NewError(http.StatusForbidden, 40300, "forbidden")
	ErrNotFound     = NewError(http.StatusNotFound, 40400, "resource not found")
	ErrConflict     = NewError(http.StatusConflict, 40900, "conflict")
	ErrInternal     = NewError(http.StatusInternalServerError, 50000, "internal server error")
)

func HandleError(c *echo.Context, err error) {
	if response, unwrapErr := echo.UnwrapResponse(c.Response()); unwrapErr == nil && response.Committed {
		return
	}
	var apiErr *Error
	switch {
	case errors.As(err, &apiErr):
		if apiErr.cause != nil && apiErr.status >= 500 {
			c.Logger().Error("API request failed", "cause", apiErr.cause, "path", c.Path())
		}
	case errors.Is(err, echo.ErrNotFound), errors.Is(err, echo.ErrMethodNotAllowed):
		http.NotFound(c.Response(), c.Request())
		return
	default:
		c.Logger().Error("API request failed", "cause", err, "path", c.Path())
		apiErr = ErrInternal
	}
	_ = c.JSON(apiErr.status, apiErr.body)
}
