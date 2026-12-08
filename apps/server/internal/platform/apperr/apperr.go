// Package apperr is how business code says why something failed, without knowing about HTTP: the handler layer
// (platform/httpx) turns these into status codes, keeping the message for people.
package apperr

import (
	"errors"
	"fmt"
)

type Kind int

const (
	Invalid Kind = iota + 1
	// NotFound: it doesn't exist, or the caller may not see it.
	NotFound
	// Forbidden: the caller may see it but not do this.
	Forbidden
	// TooMany: too many attempts; try again later.
	TooMany
)

type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func Invalidf(format string, a ...any) error {
	return &Error{Kind: Invalid, Msg: fmt.Sprintf(format, a...)}
}

func TooManyf(format string, a ...any) error {
	return &Error{Kind: TooMany, Msg: fmt.Sprintf(format, a...)}
}

var ErrNotFound = &Error{Kind: NotFound, Msg: "Not Found"}

func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}
