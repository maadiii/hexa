package errors

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/errors"
)

func StatusOf(err error) int {
	appErr := coded(err)
	if appErr == nil {
		return http.StatusInternalServerError
	}

	if s, ok := statuses[appErr.code]; ok {
		return s
	}

	return http.StatusInternalServerError
}

func ErrorHandler(devMode bool) app.HandlerFunc {
	return func(c context.Context, rc *app.RequestContext) {
		rc.Next(c)
		if len(rc.Errors) == 0 {
			return
		}

		err := rc.Errors[len(rc.Errors)-1]
		if _, ok := AsType[*Error](err); !ok {
			res := map[string]string{"KEY": internalKey}
			if devMode {
				res["VERBOSE"] = fmt.Sprintf("%+v", err.Err)
			}

			rc.AbortWithStatusJSON(http.StatusInternalServerError, res)

			return
		}

		appErr := lastCodedError(rc.Errors)
		res := map[string]any{"KEY": appErr.key}
		if appErr.code == CodeInternal {
			res["KEY"] = makeErrorKey(http.StatusText(http.StatusInternalServerError))
		}
		if devMode {
			res["VERBOSE"] = fmt.Sprintf("%+v", appErr.error)
		}

		rc.AbortWithStatusJSON(StatusOf(appErr), res)
	}
}

func lastCodedError(errs []*errors.Error) *Error {
	for _, err := range slices.Backward(errs) {
		if appErr := coded(err); appErr != nil {
			return appErr
		}
	}

	return nil
}

func NotFound(what string) error {
	return WrapCK(nil, CodeNotFound, fmt.Sprintf("%s not found", what))
}

func Unauthorized() error {
	return WrapCK(nil, CodeUnauthorized, "unauthorized")
}

func Forbidden() error {
	return WrapCK(nil, CodeForbidden, "forbidden")
}

func BadGateway(err error) error {
	return WrapCK(err, CodeBadGateway, "bad gateway")
}

var statuses = map[Code]int{
	CodeInternal:      http.StatusInternalServerError,
	CodeNotFound:      http.StatusNotFound,
	CodeAlreadyExists: http.StatusConflict,
	CodeUnauthorized:  http.StatusUnauthorized,
	CodeForbidden:     http.StatusForbidden,
	CodeBadRequest:    http.StatusBadRequest,
	CodeBadGateway:    http.StatusBadGateway,
	CodeNotAllowed:    http.StatusMethodNotAllowed,
	CodeToManyRequest: http.StatusTooManyRequests,
	CodeConflict:      http.StatusConflict,
}
