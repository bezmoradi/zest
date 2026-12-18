package contracts

type Sanitizer interface {
	Sanitize(text string) string
	Prose(text string) string
	ProseCounted(text string) (string, int)
	Reveal(text string) string
	Width(text string) int
	NewStream() SanitizerStream
	NewProseStream() SanitizerStream
}
