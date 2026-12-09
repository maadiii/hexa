package errors

import (
	"context"
	"fmt"
	"net/http"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func UnaryServerInterceptor(devMode bool) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		resp, err := handler(ctx, req)
		if err == nil {
			return resp, nil
		}

		if _, ok := status.FromError(err); ok && coded(err) == nil {
			return resp, err
		}

		st := GRPCStatusOf(err)
		if devMode {
			st, _ = st.WithDetails(&errdetails.DebugInfo{
				Detail: fmt.Sprintf("%+v", err),
			})
		}

		return resp, st.Err()
	}
}

func UnaryClientInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any,
		cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
	) error {
		return FromGRPC(invoker(ctx, method, req, reply, cc, opts...))
	}
}

func GRPCStatusOf(err error) *status.Status {
	appErr := coded(err)
	if appErr == nil {
		return status.New(codes.Internal, "internal error")
	}

	c, ok := grpcCodes[appErr.code]
	if !ok {
		c = codes.Internal
	}

	msg := appErr.key
	if appErr.code == CodeInternal {
		msg = makeErrorKey(http.StatusText(http.StatusInternalServerError))
	}

	return status.New(c, msg)
}

func ToGRPC(err error) error {
	if err == nil {
		return nil
	}

	return GRPCStatusOf(err).Err()
}

func FromGRPC(err error) error {
	if err == nil {
		return nil
	}

	st, ok := status.FromError(err)
	if !ok {
		return WrapCK(err, CodeInternal, "internal error")
	}

	code, ok := fromGRPC[st.Code()]
	if !ok {
		code = CodeInternal
	}

	return WrapCK(err, code, st.Message())
}

func Unauthenticated() error {
	return WrapCK(nil, CodeUnauthorized, "unauthenticated")
}

var grpcCodes = map[Code]codes.Code{
	CodeInternal:      codes.Internal,
	CodeNotFound:      codes.NotFound,
	CodeAlreadyExists: codes.AlreadyExists,
	CodeUnauthorized:  codes.Unauthenticated,
	CodeForbidden:     codes.PermissionDenied,
	CodeBadRequest:    codes.InvalidArgument,
	CodeBadGateway:    codes.Unavailable,
	CodeNotAllowed:    codes.Unimplemented,
	CodeToManyRequest: codes.ResourceExhausted,
	CodeConflict:      codes.Aborted,
}

var fromGRPC = map[codes.Code]Code{
	codes.Internal:           CodeInternal,
	codes.Unknown:            CodeInternal,
	codes.DataLoss:           CodeInternal,
	codes.NotFound:           CodeNotFound,
	codes.AlreadyExists:      CodeAlreadyExists,
	codes.Unauthenticated:    CodeUnauthorized,
	codes.PermissionDenied:   CodeForbidden,
	codes.InvalidArgument:    CodeBadRequest,
	codes.OutOfRange:         CodeBadRequest,
	codes.FailedPrecondition: CodeConflict,
	codes.Aborted:            CodeConflict,
	codes.Unavailable:        CodeBadGateway,
	codes.DeadlineExceeded:   CodeBadGateway,
	codes.Canceled:           CodeBadGateway,
	codes.Unimplemented:      CodeNotAllowed,
	codes.ResourceExhausted:  CodeToManyRequest,
}
