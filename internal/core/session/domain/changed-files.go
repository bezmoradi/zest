package domain

type FileChange string

const (
	FileCreated FileChange = "created"
	FileChanged FileChange = "changed"
	FileDeleted FileChange = "deleted"
)

type ChangedFile struct {
	Path   string
	Change FileChange
}

func ChangedPaths(files []ChangedFile) []string {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	return paths
}
