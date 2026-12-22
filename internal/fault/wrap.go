package fault

// Error records the operation that failed while preserving the underlying error.
type Error struct {
	Op  string
	Err error
}

// Error returns the operation context followed by the underlying error.
func (e *Error) Error() string {
	if e.Op == "" {
		return e.Err.Error()
	}
	return e.Op + ": " + e.Err.Error()
}

// Unwrap returns the underlying error for errors.Is and errors.As.
func (e *Error) Unwrap() error {
	return e.Err
}

// Wrap adds operation context when err is non-nil.
func Wrap(err error, op string) error {
	if err == nil {
		return nil
	}
	return &Error{Op: op, Err: err}
}
