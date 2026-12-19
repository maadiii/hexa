package errors

import (
	"fmt"
	"io"
	"strings"
	"unsafe"

	"github.com/pkg/errors"
)

type Error struct {
	error
	key string

	code Code
}

func New(text string) error {
	return &Error{
		error: errors.New(text),
		key:   internalKey,
		code:  CodeInternal,
	}
}

func As(err error, target any) bool {
	return errors.As(err, target)
}

func HasCode(err error, code Code) bool {
	target := new(Error)
	if !errors.As(err, &target) {
		return false
	}

	return target.code == code
}

func Is(err error, target error) bool {
	targetErr := new(Error)
	if !errors.As(target, &targetErr) {
		return errors.Is(err, target)
	}

	errErr := coded(err)
	if errErr == nil {
		return false
	}

	return errErr.code == targetErr.code && errErr.key == targetErr.key
}

func Wrap(err error) error {
	if err == nil || coded(err) != nil {
		return err
	}

	return WrapCK(err, CodeInternal, "internal")
}

func WrapCK(err error, code Code, key string) error {
	if err == nil {
		return &Error{
			error: errors.New(key),
			key:   makeErrorKey(key),
			code:  code,
		}
	}

	return &Error{
		error: errors.Wrap(err, key),
		key:   makeErrorKey(key),
		code:  code,
	}
}

func (e *Error) Format(s fmt.State, verb rune) {
	if formatter, ok := e.error.(fmt.Formatter); ok {
		formatter.Format(s, verb)

		return
	}

	_, _ = io.WriteString(s, e.Error())
}

func (e *Error) Unwrap() error {
	return e.error
}

func AsType[E error](err error) (E, bool) {
	if err == nil {
		var zero E

		return zero, false
	}
	var pe *E

	return asType(err, &pe)
}

func asType[E error](err error, ppe **E) (_ E, _ bool) { //nolint
	for {
		if e, ok := err.(E); ok {
			return e, true
		}
		if x, ok := err.(interface{ As(any) bool }); ok {
			if *ppe == nil {
				*ppe = new(E)
			}
			if x.As(*ppe) {
				return **ppe, true
			}
		}
		switch x := err.(type) {
		case interface{ Unwrap() error }:
			err = x.Unwrap()
			if err == nil {
				return
			}
		case interface{ Unwrap() []error }:
			for _, err := range x.Unwrap() {
				if err == nil {
					continue
				}
				if x, ok := asType(err, ppe); ok {
					return x, true
				}
			}

			return
		default:
			return
		}
	}
}

func Join(errs ...error) error {
	n := 0
	for _, err := range errs {
		if err != nil {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	e := &joinError{
		errs: make([]error, 0, n),
	}
	for _, err := range errs {
		if err != nil {
			e.errs = append(e.errs, err)
		}
	}

	return e
}

type joinError struct {
	errs []error
}

func (e *joinError) Error() string {
	// Since Join returns nil if every value in errs is nil,
	// e.errs cannot be empty.
	if len(e.errs) == 1 {
		return e.errs[0].Error()
	}

	b := []byte(e.errs[0].Error())
	for _, err := range e.errs[1:] {
		b = append(b, '\n')
		b = append(b, err.Error()...)
	}
	// At this point, b has at least one byte '\n'.
	return unsafe.String(&b[0], len(b))
}

func (e *joinError) Unwrap() []error {
	return e.errs
}

func makeErrorKey(msg string) string {
	return strings.ToUpper(strings.ReplaceAll(msg, " ", "_"))
}

type Code int

const (
	CodeInternal Code = iota
	CodeNotFound
	CodeAlreadyExists
	CodeUnauthorized
	CodeForbidden
	CodeBadRequest
	CodeBadGateway
	CodeNotAllowed
	CodeToManyRequest
	CodeConflict
	CodeExpectationFailed
)

const internalKey = "INTERNAL"

func coded(err error) *Error {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr
	}

	return nil
}

func NotFound(what string) error {
	return WrapCK(nil, CodeNotFound, fmt.Sprintf("%s not found", what))
}

func Unauthorized(why string) error {
	return WrapCK(nil, CodeUnauthorized, why)
}

func Unauthenticated(why string) error {
	return WrapCK(nil, CodeUnauthorized, why)
}

func Forbidden(why string) error {
	return WrapCK(nil, CodeForbidden, why)
}

func BadRequest(why string) error {
	return WrapCK(nil, CodeBadRequest, why)
}

func AlreadyExists(what string) error {
	return WrapCK(nil, CodeAlreadyExists, fmt.Sprintf("%s already exists", what))
}

func ExpectationFailed(why string) error {
	return WrapCK(nil, CodeExpectationFailed, why)
}
