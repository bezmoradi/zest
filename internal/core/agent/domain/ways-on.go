package domain

const imageStays = "; the image stays in this conversation and goes out with every prompt: "

type WaysOn struct {
	OtherModel   string
	RefusedImage string
	FullContext  string
	NewSession   string
}

var (
	TerminalWays = WaysOn{
		OtherModel:   "; /model or --model picks another",
		RefusedImage: imageStays + "/fork goes back to before it, /new starts over",
		FullContext:  ". Summarize it with /compact, or start a new session (/new)",
		NewSession:   "start a new session (/new)",
	}
	PrintWays = WaysOn{
		OtherModel:   "; --model picks another",
		RefusedImage: imageStays + "open the session in a terminal, where /fork goes back to before it, or start over without --resume or --continue",
		FullContext:  ". Open the session in a terminal, where /compact summarizes it and /new starts a new one",
		NewSession:   "start a new session",
	}
	EditorWays = WaysOn{
		OtherModel:   "; pick another model in the editor",
		RefusedImage: imageStays + "start a new session, or open this one in a terminal, where /fork goes back to before it",
		FullContext:  ". Summarize it with /compact, or start a new session",
		NewSession:   "start a new session",
	}
)

func (w WaysOn) ForHelper(ownModel bool) WaysOn {
	w.RefusedImage = ""
	w.FullContext = ""
	w.NewSession = "starting it again gives it a new conversation"
	if ownModel {
		w.OtherModel = "; explore.model in the config names the explore helper's model"
	}
	return w
}
