package app

type ErrorCode int

const (
	CodeInvalidArgument ErrorCode = iota + 1
	CodeAlreadyExists
	CodeUnauthenticated
	CodePermissionDenied
	CodeNotFound
	CodeResourceExhausted
	CodeInternal
)

type Error struct {
	Code    ErrorCode
	Message string
	Err     error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

func invalidArgument(msg string) error {
	return &Error{Code: CodeInvalidArgument, Message: msg}
}

func alreadyExists(msg string) error {
	return &Error{Code: CodeAlreadyExists, Message: msg}
}

func unauthenticated(msg string, cause error) error {
	return &Error{Code: CodeUnauthenticated, Message: msg, Err: cause}
}

func permissionDenied(msg string) error {
	return &Error{Code: CodePermissionDenied, Message: msg}
}

func notFound(msg string, cause error) error {
	return &Error{Code: CodeNotFound, Message: msg, Err: cause}
}

func resourceExhausted(msg string) error {
	return &Error{Code: CodeResourceExhausted, Message: msg}
}

func internal(msg string, cause error) error {
	return &Error{Code: CodeInternal, Message: msg, Err: cause}
}
