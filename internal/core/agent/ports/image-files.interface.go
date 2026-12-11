package ports

type ImageFiles interface {
	ReadImage(path string, limit int64) ([]byte, error)
}
