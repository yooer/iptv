package apierr

import (
	"errors"
	"fmt"
	"testing"
)

func TestErr(t *testing.T) {
	base := New("x.too_short", "太短")
	e := base.With("min", 8)
	if !errors.Is(e, base) || errors.Is(base, New("x.too_short", "太短")) {
		t.Fatal("errors.Is 判断错误")
	}
	wrapped := fmt.Errorf("包装: %w", e)
	got := From(wrapped)
	if got == nil || got.Code != "x.too_short" || got.Params["min"] != 8 || got.Error() != "太短" {
		t.Fatalf("From = %+v", got)
	}
	if From(errors.New("普通错误")) != nil {
		t.Fatal("普通错误不应返回 *Error")
	}
	if e2 := e.With("max", 9); e2.Params["min"] != 8 || !errors.Is(e2, base) {
		t.Fatalf("参数应叠加: %+v", e2.Params)
	}
}
