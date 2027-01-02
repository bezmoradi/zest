package wire

import "sync/atomic"

type ListedModel struct {
	Window        int64
	LongestAnswer int64
	Efforts       []string
}

func (m ListedModel) AnswerLimit(asked int) int {
	if m.LongestAnswer > 0 {
		return int(min(int64(asked), m.LongestAnswer))
	}
	return asked
}

type ListedModels struct {
	read atomic.Pointer[listing]
}

type listing struct {
	from   string
	models map[string]ListedModel
}

func (l *ListedModels) Keep(from string, models map[string]ListedModel) {
	l.read.Store(&listing{from: from, models: models})
}

func (l *ListedModels) Of(from, model string) ListedModel {
	if read := l.read.Load(); read != nil && read.from == from {
		return read.models[model]
	}
	return ListedModel{}
}

func (l *ListedModels) Efforts(model string) []string {
	if read := l.read.Load(); read != nil {
		return read.models[model].Efforts
	}
	return nil
}
