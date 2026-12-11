package contracts

type Sanitizer interface {
	Sanitize(text string) string
	Reveal(text string) string
	NewStream() SanitizerStream
}
