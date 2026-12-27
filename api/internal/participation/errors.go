package participation

import "net/http"

// Error is a safe participation failure.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
}

func (e *Error) Error() string {
	if e == nil {
		return "participation error"
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func fail(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func invalid(fields map[string]string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "Check the submitted fields.", Fields: fields}
}
