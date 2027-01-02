package domain

import "fmt"

const SavedOutputCap = 32 << 20

var SavedOutputCutLine = fmt.Sprintf("[the saved copy was cut at %d MiB; the rest of the output wasn't saved]\n", SavedOutputCap>>20)

func SavedOutputNote(path string, cut bool) string {
	what := "The full output"
	if cut {
		what = fmt.Sprintf("The first %d MiB of the output", SavedOutputCap>>20)
	}
	return fmt.Sprintf("%s is saved in %s; read it with the read tool.", what, path)
}

func SavedOutputWarning(callID string, err error) string {
	return fmt.Sprintf("warning: couldn't save the full output of call %s, so the model got only the cut output: %v", callID, err)
}
