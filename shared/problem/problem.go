package problem

import (
	"context"
	"errors"

	"github.com/kodeandr/go_development/api/rpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Error struct {
	Status                                     codes.Code
	Code, Message, Field, Requested, Remaining string
}

func (e *Error) Error() string { return e.Message }

func Invalid(field, message string) *Error {
	return &Error{Status: codes.InvalidArgument, Code: "INVALID_ARGUMENT", Message: message, Field: field}
}

func Unauthorized() *Error {
	return &Error{Status: codes.Unauthenticated, Code: "UNAUTHENTICATED", Message: "missing or invalid credentials"}
}

func From(err error) (*Error, bool) {
	var p *Error
	ok := errors.As(err, &p)
	return p, ok
}

func (e *Error) Detail() *rpc.ErrorDetail {
	return &rpc.ErrorDetail{Code: e.Code, Message: e.Message, Field: e.Field, Requested: e.Requested, Remaining: e.Remaining}
}

func RPC(err error) error {
	if err == nil {
		return nil
	}
	if p, ok := From(err); ok {
		st := status.New(p.Status, p.Message)
		if detailed, detailErr := st.WithDetails(p.Detail()); detailErr == nil {
			return detailed.Err()
		}
		return st.Err()
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request timed out")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	default:
		return status.Error(codes.Internal, "internal server error")
	}
}
