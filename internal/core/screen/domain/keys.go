package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	KeysTable       = "ui.keys"
	KeyOfCommands   = "ui.commands_key"
	lineBreakPasted = "ctrl+j"
)

type KeyAction string

const (
	NoAction          KeyAction = ""
	DeleteToLineEnd   KeyAction = "delete_to_line_end"
	DeleteToLineStart KeyAction = "delete_to_line_start"
	DeleteWord        KeyAction = "delete_word"
	LeaveZest         KeyAction = "exit"
	NewLine           KeyAction = "new_line"
	OpenOutput        KeyAction = "open_output"
	PasteImage        KeyAction = "paste_image"
	QueuePrompt       KeyAction = "queue_prompt"
	Suspend           KeyAction = "suspend"
	SwitchAutopilot   KeyAction = "switch_autopilot"
)

type OwnKey struct {
	Action   KeyAction
	Name     string
	Key      string
	EditsToo bool
}

func OwnKeys() []OwnKey {
	return []OwnKey{
		{Action: DeleteToLineEnd, Name: "Delete to line end key", Key: "ctrl+k"},
		{Action: DeleteToLineStart, Name: "Delete to line start key", Key: "ctrl+u"},
		{Action: DeleteWord, Name: "Delete word key", Key: "ctrl+w"},
		{Action: LeaveZest, Name: "Exit key", Key: "ctrl+d", EditsToo: true},
		{Action: NewLine, Name: "New line key", Key: lineBreakPasted},
		{Action: OpenOutput, Name: "Open output key", Key: "ctrl+o"},
		{Action: PasteImage, Name: "Paste image key", Key: "ctrl+v"},
		{Action: QueuePrompt, Name: "Queue prompt key", Key: "alt+enter"},
		{Action: Suspend, Name: "Suspend key", Key: "ctrl+z"},
		{Action: SwitchAutopilot, Name: "Autopilot key", Key: "shift+tab"},
	}
}

func fixedKeys() []string {
	return []string{"enter", "shift+enter", "esc", "ctrl+c", "tab", "up", "down", "left", "right", "home", "end", "pgup", "pgdown", "backspace", "delete"}
}

func movedByArrowsToo() []string {
	return []string{"ctrl+p", "ctrl+n"}
}

type Shortcuts map[KeyAction]string

func (a KeyAction) Setting() string {
	return KeysTable + "." + string(a)
}

func (k Shortcuts) Of(action KeyAction) string {
	if key, set := k[action]; set {
		return key
	}
	return ownKeyOf(action).Key
}

func ownKeyOf(action KeyAction) OwnKey {
	own := OwnKeys()
	at := slices.IndexFunc(own, func(o OwnKey) bool { return o.Action == action })
	if at < 0 {
		return OwnKey{}
	}
	return own[at]
}

func (o OwnKey) InSentence() string {
	return strings.ToLower(o.Name[:1]) + o.Name[1:]
}

type Place int

const (
	AtInput Place = iota
	OverOutput
	AtApproval
	InPanel
)

func (k Shortcuts) In(place Place) Shortcuts {
	switch place {
	case AtInput, OverOutput:
		return k
	case AtApproval, InPanel:
	}
	return nil
}

func (k Shortcuts) Shown(action KeyAction) string {
	return ShownKey(k.Of(action))
}

func (k Shortcuts) Changed(action KeyAction) bool {
	return k.Of(action) != ownKeyOf(action).Key
}

func (k Shortcuts) Action(key string) KeyAction {
	for _, own := range OwnKeys() {
		if k.Of(own.Action) == key {
			return own.Action
		}
	}
	return NoAction
}

func (k Shortcuts) LeavesToEditor(key string) bool {
	at := slices.IndexFunc(OwnKeys(), func(own OwnKey) bool { return own.Key == key })
	if at < 0 {
		return k.Action(key) == NoAction
	}
	return OwnKeys()[at].EditsToo
}

func cantBe(setting, key string, why error) string {
	return fmt.Sprintf("%s can't be %q: %v", setting, key, why)
}

type KeyError struct {
	Setting string
	Problem string
}

func (e *KeyError) Error() string { return e.Problem }

func (k Shortcuts) Check(keyOfCommands string, editor []string) error {
	kept := reserved(editor)
	for _, own := range OwnKeys() {
		key := k.Of(own.Action)
		if key == own.Key {
			continue
		}
		if why := k.refused(own, key, keyOfCommands, kept); why != nil {
			return &KeyError{Setting: own.Action.Setting(), Problem: cantBe(own.Action.Setting(), key, why)}
		}
	}
	if keyOfCommands == "" {
		return nil
	}
	if why := k.CheckKeyOfCommands(keyOfCommands, editor); why != nil {
		return &KeyError{Setting: KeyOfCommands, Problem: cantBe(KeyOfCommands, keyOfCommands, why)}
	}
	return nil
}

func (k Shortcuts) refused(own OwnKey, key, keyOfCommands string, kept func(string) bool) error {
	if err := checkShortcut(key, kept); err != nil {
		return err
	}
	if key == lineBreakPasted && own.Action != NewLine {
		return errors.New("some terminals send a line break of pasted text as " + ShownKey(key) + ", so only " + NewLine.Setting() + " can have it")
	}
	other := KeyOfCommands
	if key != keyOfCommands {
		at := slices.IndexFunc(OwnKeys(), func(o OwnKey) bool { return o.Action != own.Action && k.Of(o.Action) == key })
		if at < 0 {
			return nil
		}
		other = OwnKeys()[at].Action.Setting()
	}
	return fmt.Errorf("%s is the key of %s, and a key does one thing: give one of them another", ShownKey(key), other)
}

func (k Shortcuts) CheckPressedForCommands(key string, editor []string) error {
	if action := k.Action(key); action != NoAction {
		return fmt.Errorf("%s is already the %s", ShownKey(key), ownKeyOf(action).InSentence())
	}
	return k.CheckKeyOfCommands(key, editor)
}

func (k Shortcuts) CheckKeyOfCommands(text string, editor []string) error {
	kept := reserved(editor)
	return checkShortcut(text, func(key string) bool {
		return key == lineBreakPasted || kept(key) || k.Action(key) != NoAction
	})
}

func reserved(editor []string) func(key string) bool {
	return func(key string) bool {
		if slices.Contains(fixedKeys(), key) {
			return true
		}
		moves := slices.ContainsFunc(OwnKeys(), func(own OwnKey) bool { return own.Key == key && !own.EditsToo })
		return slices.Contains(editor, key) && !moves && !slices.Contains(movedByArrowsToo(), key)
	}
}
