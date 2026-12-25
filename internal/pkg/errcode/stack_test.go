package errcode

import (
	"errors"
	"strings"
	"testing"
)

func TestStack(t *testing.T) {
	cause := errors.New("internal")
	err := Wrap(cause, "first")
	outer := Wrap(err, "second")
	if Wrap(nil, "empty") != nil || !errors.Is(outer, cause) || Stack(err) != Stack(outer) || !strings.Contains(Stack(err), "TestStack") {
		t.Fatal(outer)
	}
}
