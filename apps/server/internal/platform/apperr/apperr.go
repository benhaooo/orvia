// Package apperr 让业务层无需感知 HTTP 即可表达失败原因：由 handler 层（platform/httpx）映射为状态码，并保留面向用户的错误信息。
package apperr

import (
	"errors"
	"fmt"
)

type Kind int

const (
	Invalid Kind = iota + 1
	// NotFound 表示资源不存在，或调用方无权查看（对外统一按不存在处理）。
	NotFound
	// Forbidden 表示调用方可见该资源，但无权执行此操作。
	Forbidden
	// TooMany 表示请求或尝试次数过多，需稍后重试。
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
