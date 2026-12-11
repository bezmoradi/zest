package ports

type ProviderRegistry interface {
	Register(p Provider) error
	Lookup(name string) (Provider, error)
	Names() []string
}
