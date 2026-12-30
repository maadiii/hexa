package apperr

import "fmt"

type Error struct {
	error

	Code string
}

func (e *Error) Error() string {
	if e.error != nil {
		return fmt.Sprintf("%s: %s", e.Code, e.error.Error())
	}

	return e.Code
}

func (e *Error) Unwrap() error { return e.error }

func NotFound(err error) error {
	return &Error{error: err, Code: CodeNotFound}
}

func BadRequest(err error) error {
	return &Error{error: err, Code: CodeBadRequest}
}

func Forbidden(err error) error {
	return &Error{error: err, Code: CodeForbidden}
}

func Unauthorized(err error) error {
	return &Error{error: err, Code: CodeUnauthorized}
}

const (
	CodeNotFound     = "NOT_FOUND"
	CodeBadRequest   = "BAD_REQUEST"
	CodeUnauthorized = "UNAUTHORIZED"
	CodeForbidden    = "FORBIDDEN"
)
