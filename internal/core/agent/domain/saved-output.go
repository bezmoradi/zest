package domain

import "fmt"

const SavedOutputCap = 32 << 20

const SavedOutputCutLine = "[the saved copy was cut at 32 MiB; the rest of the output wasn't saved]\n"

func SavedOutputNote(path string, cut, readTool bool) string {
	what := "The full output"
	if cut {
		what = "The first 32 MiB of the output"
	}
	if readTool {
		return fmt.Sprintf("%s is saved in %s; read it with the read tool.", what, path)
	}
	return fmt.Sprintf("%s is saved in %s.", what, path)
}

func SavedOutputWarning(callID string, err error) string {
	return fmt.Sprintf("warning: couldn't save the full output of call %s, so the model got only the cut output: %v", callID, err)
}
