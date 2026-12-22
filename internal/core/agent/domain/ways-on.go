package domain

const imageStays = "; the image stays in this conversation and goes out with every prompt: "

type WaysOn struct {
	OtherModel   string
	RefusedImage string
}

var (
	TerminalWays = WaysOn{
		OtherModel:   "; /model or --model picks another",
		RefusedImage: imageStays + "/fork goes back to before it, /new starts over",
	}
	PrintWays = WaysOn{
		OtherModel:   "; --model picks another",
		RefusedImage: imageStays + "open the session in a terminal, where /fork goes back to before it, or start over without --resume or --continue",
	}
	EditorWays = WaysOn{
		OtherModel:   "; pick another model in the editor",
		RefusedImage: imageStays + "start a new session, or open this one in a terminal, where /fork goes back to before it",
	}
)

func (w WaysOn) ForHelper(ownModel bool) WaysOn {
	w.RefusedImage = ""
	if ownModel {
		w.OtherModel = "; explore.model in the config names the explore helper's model"
	}
	return w
}
