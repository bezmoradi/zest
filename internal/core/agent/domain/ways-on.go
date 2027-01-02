package domain

const (
	imageStays  = "; the image stays in this conversation and goes out with every prompt: "
	keySent     = "; `zest key status` shows which key Zest sent and where it came from"
	keyChanging = "; K in the list of `/provider` changes the API key"
	keyAdding   = "; K in the list of `/provider` adds one"
	keySaving   = "; `zest key set` saves one"

	WebGatewayHint = "\nthis endpoint may not support the provider's web tools; `zest config set web.enabled false` turns them off"
)

type WaysOn struct {
	OtherModel   string
	RefusedImage string
	FullContext  string
	NewSession   string
	RefusedKey   string
	MissingKey   string
	UnpaidKey    string
}

var (
	TerminalWays = WaysOn{
		OtherModel:   "; `/model` or `--model` picks another",
		RefusedImage: imageStays + "`/fork` goes back to before it, `/new` starts over",
		FullContext:  ". Summarize it with `/compact`, or start a new session (`/new`)",
		NewSession:   "start a new session (`/new`)",
		RefusedKey:   keyChanging,
		MissingKey:   keyAdding,
		UnpaidKey:    keyChanging,
	}
	PrintWays = WaysOn{
		OtherModel:   "; `--model` picks another",
		RefusedImage: imageStays + "open the session in a terminal, where `/fork` goes back to before it, or start over without `--resume` or `--continue`",
		FullContext:  ". Open the session in a terminal, where `/compact` summarizes it and `/new` starts a new one",
		NewSession:   "start a new session",
		RefusedKey:   keySent,
		MissingKey:   keySaving,
	}
	EditorWays = WaysOn{
		OtherModel:   "; pick another model in the editor",
		RefusedImage: imageStays + "start a new session, or open this one in a terminal, where `/fork` goes back to before it",
		FullContext:  ". Summarize it with `/compact`, or start a new session",
		NewSession:   "start a new session",
		RefusedKey:   keySent,
		MissingKey:   keySaving,
	}
)

func (w WaysOn) Hints() []string {
	return []string{w.OtherModel, w.RefusedImage, w.FullContext, w.NewSession, w.RefusedKey, w.MissingKey, w.UnpaidKey, WebGatewayHint}
}

func (w WaysOn) ForHelper(ownModel bool) WaysOn {
	w.RefusedImage = ""
	w.FullContext = ""
	w.NewSession = "starting it again gives it a new conversation"
	return w.ForModel(ownModel)
}

func (w WaysOn) ForModel(own bool) WaysOn {
	if own {
		w.OtherModel = ""
	}
	return w
}
