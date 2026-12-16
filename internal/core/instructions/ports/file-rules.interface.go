package ports

type FileRules interface {
	SecretName(path string) bool
	ZestFolder(path string) bool
}
