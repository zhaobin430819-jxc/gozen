package errcode

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

type wrapped struct {
	error
	frames []uintptr
}

func (e *wrapped) Unwrap() error { return e.error }

// Wrap 保留错误链，只在第一次包装时捕获调用位置。
func Wrap(err error, message string) error {
	if err == nil {
		return nil
	}
	next := fmt.Errorf("%s: %w", message, err)
	var prior *wrapped
	if errors.As(err, &prior) {
		return next
	}
	pc := make([]uintptr, 32)
	n := runtime.Callers(2, pc)
	return &wrapped{next, pc[:n]}
}

func Stack(err error) string {
	var e *wrapped
	if !errors.As(err, &e) {
		return ""
	}
	frames := runtime.CallersFrames(e.frames)
	var b strings.Builder
	for {
		f, more := frames.Next()
		fmt.Fprintf(&b, "%s %s:%d\n", f.Function, f.File, f.Line)
		if !more {
			break
		}
	}
	return b.String()
}
