package types

// InputError is a mistake the person filling in a form can correct. Field names
// the form control and Message is written for them, so it is shown unchanged.
// Err keeps the internal cause for errors.Is without exposing it.
type InputError struct {
	Field   string
	Message string
	Err     error
}

func (e *InputError) Error() string { return e.Message }

func (e *InputError) Unwrap() error { return e.Err }
