package domain

type Notice struct {
	Text string
	Own  []string
}

func OwnNotices(texts ...string) []Notice {
	notices := make([]Notice, len(texts))
	for i, text := range texts {
		notices[i] = Notice{Text: text, Own: []string{text}}
	}
	return notices
}

func Notices(texts []string, own ...string) []Notice {
	notices := make([]Notice, len(texts))
	for i, text := range texts {
		notices[i] = Notice{Text: text, Own: own}
	}
	return notices
}

func NoticeTexts(notices []Notice) []string {
	texts := make([]string, len(notices))
	for i, n := range notices {
		texts[i] = n.Text
	}
	return texts
}
