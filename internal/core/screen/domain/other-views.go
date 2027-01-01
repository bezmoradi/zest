package domain

import (
	"fmt"
	"slices"
	"unicode/utf8"
)

const (
	maxViewRecords = 40
	maxViewValues  = 8
	maxViewChars   = 4000
)

type Viewed struct {
	Session     string
	Root        string
	ReadOnly    bool
	CallID      string
	Tool        string
	Input       string
	State       State
	HasExitCode bool
	ExitCode    int
	Text        string
}

type ViewReply struct {
	Records     []Record
	NetworkUses int
}

func CheckView(records []Record) error {
	if len(records) > maxViewRecords {
		return fmt.Errorf("it gave %d records, and at most %d are allowed", len(records), maxViewRecords)
	}
	return checkRecords(records, maxViewChars, func(text string, role Role) error { return checkOtherForm(Form{Text: text, Role: role}) })
}

func checkRecords(records []Record, mostChars int, check func(text string, role Role) error) error {
	chars := 0
	for at, record := range records {
		if len(record.Values)+len(record.Text) > maxViewValues {
			return fmt.Errorf("its record %d has %d texts, and at most %d are allowed", at+1, len(record.Values)+len(record.Text), maxViewValues)
		}
		if record.Name == "" && (len(record.Text) == 0 || len(record.Values) > 0) {
			return fmt.Errorf("its record %d needs a name, or a text and no values", at+1)
		}
		for _, value := range slices.Concat([]Value{{Text: record.Name, Role: Plain}}, record.Values, record.Text) {
			if err := check(value.Text, value.Role); err != nil {
				return fmt.Errorf("its record %d: %w", at+1, err)
			}
			chars += utf8.RuneCountInString(value.Text)
		}
	}
	if chars > mostChars {
		return fmt.Errorf("its texts have %d characters, and at most %d are allowed", chars, mostChars)
	}
	return nil
}
