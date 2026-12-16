package contracts

type Tracer interface {
	Trace(kind string, fields ...any)
}
