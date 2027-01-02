package domain

func HelperModel(own, sessionModel string) (model string, followsSession bool) {
	if own == "" {
		return sessionModel, true
	}
	return own, false
}
