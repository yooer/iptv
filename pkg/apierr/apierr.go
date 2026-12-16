// Package apierr 定义可展示给用户的接口错误：稳定的错误码 + 中文默认文字 + 参数。
//
// 前端按错误码在当前语言的词条里找到对应文字（errors.<code>），找不到时显示中文默认文字。
// 基座和各模块统一使用，便于多语言。
package apierr

import "errors"

// Error 是带错误码的错误。用 errors.Is 比较时按指针判断，所以预定义的错误应作为包级变量。
type Error struct {
	Code   string         // 如 auth.bad_credentials
	Msg    string         // 中文默认文字，也用于日志
	Params map[string]any // 词条中的参数，如 {min: 8}
	base   *Error
}

// New 创建错误。
func New(code, msg string) *Error { return &Error{Code: code, Msg: msg} }

func (e *Error) Error() string { return e.Msg }

// With 返回带参数的副本；副本与原错误 errors.Is 相等。
func (e *Error) With(key string, v any) *Error {
	p := map[string]any{key: v}
	for k, val := range e.Params {
		if k != key {
			p[k] = val
		}
	}
	root := e
	if e.base != nil {
		root = e.base
	}
	return &Error{Code: e.Code, Msg: e.Msg, Params: p, base: root}
}

// Is 让带参数的副本与原错误相等。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok {
		return false
	}
	return e == t || (e.base != nil && e.base == t)
}

// From 取出错误链中的 *Error；不是可展示错误时返回 nil。
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// 通用错误。
var (
	BadRequest = New("common.bad_request", "请求格式错误")
	Forbidden  = New("common.forbidden", "没有权限执行此操作")
	CSRF       = New("common.csrf", "请求校验失败，请刷新页面后重试")
	Internal   = New("common.internal", "系统内部错误")
	NotFound   = New("common.not_found", "资源不存在")
)
