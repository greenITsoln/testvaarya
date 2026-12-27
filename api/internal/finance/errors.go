package finance

import "errors"

var (
	errNegative = errors.New("negative amount")
	errOverflow = errors.New("amount overflow")
	errRate     = errors.New("invalid rate")
)

// Error is a safe finance failure with an HTTP status and stable code.
type Error struct {
	Code    string
	Message string
	Status  int
	Fields  map[string]string
	Issues  any
}

func (e *Error) Error() string {
	if e == nil {
		return "finance error"
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func fail(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}
