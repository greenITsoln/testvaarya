package payment

import "net/http"

// Error is a safe payment failure.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e == nil {
		return "payment error"
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func fail(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// GateError is returned when an unpaid edit must stop.
type GateError struct {
	Status  int
	Code    string
	Message string
}

func (e *GateError) Error() string {
	if e == nil {
		return "payment gate"
	}
	return e.Message
}

// GateFailure exposes a safe code for the unpaid-edit gate.
func (e *GateError) GateFailure() (int, string, string) {
	if e == nil {
		return http.StatusConflict, "payment_in_flight", "A payment may be in progress."
	}
	return e.Status, e.Code, e.Message
}

func gate(code, message string) *GateError {
	return &GateError{Status: http.StatusConflict, Code: code, Message: message}
}
