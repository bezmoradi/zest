package contracts

type SanitizerStream interface {
	Write(p []byte) string
	Flush() string
	Hidden() int
}
