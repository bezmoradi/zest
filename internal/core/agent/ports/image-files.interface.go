package ports

type ImageFiles interface {
	ReadImage(path string) ([]byte, error)
}
