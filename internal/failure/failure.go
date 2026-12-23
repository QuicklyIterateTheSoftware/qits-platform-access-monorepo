// Package failure is the error that ends a command: a message for a person,
// which holds no token, and the exit code.
package failure

import "fmt"

const (
	// Failed: the platform or the network refused or failed.
	Failed = 1
	// Usage: the command was used wrongly, or there is no usable session.
	Usage = 2
)

// Error is printed as it is, on stderr. One without a message only sets the
// exit code.
type Error struct {
	Message string
	Exit    int
	// Status is the HTTP status of a refusal, else 0.
	Status int
	// Code is the service's own word for a refusal, such as LEASE_ENDED, or "".
	Code string
}

func (e *Error) Error() string { return e.Message }

func Failedf(format string, args ...any) *Error {
	return &Error{Message: fmt.Sprintf(format, args...), Exit: Failed}
}

func Usagef(format string, args ...any) *Error {
	return &Error{Message: fmt.Sprintf(format, args...), Exit: Usage}
}
