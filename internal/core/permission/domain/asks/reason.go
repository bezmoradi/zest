package asks

type Reason struct {
	kind Kind
	text string
}

func (k Kind) Reason(text string) Reason {
	if k.name == "" || text == "" {
		panic("a reason to ask needs a kind and a text, and got " + `"` + k.name + `" and "` + text + `"`)
	}
	return Reason{kind: k, text: text}
}

func (r Reason) Text() string {
	return r.text
}

func (r Reason) Kind() Kind {
	return r.kind
}
