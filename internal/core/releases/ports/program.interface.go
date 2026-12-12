package ports

type Program interface {
	CheckWritable() error
	Replace(program []byte) error
}
