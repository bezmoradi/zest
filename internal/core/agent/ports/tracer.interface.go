package ports

type Tracer interface {
	Trace(kind string, fields ...any)
}
