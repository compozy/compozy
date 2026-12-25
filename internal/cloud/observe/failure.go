// SPDX-License-Identifier: FSL-1.1-MIT

package observe

import (
	"context"
	"errors"
	"net"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// classifiedError is an error that names its own cause, for example with the HTTP status of a provider.
type classifiedError interface {
	error
	ErrorClass() string
}

// ErrorClass names the cause of an error for logs. The text of an error can contain an address, a URL or a
// stored value, so a log line never contains that text.
func ErrorClass(err error) string {
	if err == nil {
		return ""
	}
	if failure, ok := errors.AsType[classifiedError](err); ok {
		return failure.ErrorClass()
	}
	if failure, ok := errors.AsType[*pgconn.PgError](err); ok {
		return "postgres_" + failure.Code
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, pgx.ErrNoRows):
		return "no_rows"
	}
	if _, ok := errors.AsType[*pgconn.ConnectError](err); ok {
		return "postgres_connect"
	}
	if _, ok := errors.AsType[net.Error](err); ok {
		return "network"
	}
	return "other"
}
