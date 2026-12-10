package contracts

type Sanitizer interface {
	Sanitize(text string) string
	NewStream() SanitizerStream
}
