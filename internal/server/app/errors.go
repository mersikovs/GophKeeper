package app

// ErrorCode — код прикладной ошибки, который gRPC-адаптер переводит в codes.Code.
type ErrorCode int

// Коды прикладных ошибок: InvalidArgument, AlreadyExists, Unauthenticated,
// PermissionDenied, NotFound, ResourceExhausted и Internal.
const (
	CodeInvalidArgument ErrorCode = iota + 1
	CodeAlreadyExists
	CodeUnauthenticated
	CodePermissionDenied
	CodeNotFound
	CodeResourceExhausted
	CodeInternal
)

// Error — прикладная ошибка с кодом, безопасным для клиента сообщением и
// внутренней причиной Err, которая не должна попадать в ответ.
type Error struct {
	Code    ErrorCode
	Message string
	Err     error
}

// Error возвращает сообщение для клиента.
func (e *Error) Error() string { return e.Message }

// Unwrap возвращает внутреннюю причину для errors.Is/errors.As.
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
