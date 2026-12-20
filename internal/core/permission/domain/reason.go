package domain

const (
	asks               = "asks: "
	AsksRepeat         = asks + "it repeats an action whose outcome is unknown after a crash"
	AsksNotPlain       = asks + "not one plain command, which your allowlist can't cover"
	AsksQuotedWord     = asks + "a quoted word, which your allowlist never matches"
	AsksPathTrap       = asks + "PATH could run a program from the project in place of the allowlisted one"
	AsksNotAllowlisted = asks + "not on your allowlist"
	AsksOutside        = asks + "outside the project"
	AsksHardLink       = asks + readHardLinkWhere
	AsksProtected      = asks + "a protected path"
	AsksSecret         = asks + "a secret-looking file"
	AsksHomeRoot       = asks + "the session root is your home folder or holds it"
	AsksAutopilotOff   = asks + "autopilot is off"
	AsksReviewer       = autopilotAsks + "a /review reviewer's calls always ask"
)

func AsksBecause(why string) string {
	return asks + why
}

func AsksMCPNotAllowed(tool string) string {
	return asks + "the MCP tool " + tool + " isn't always allowed"
}
