package jsonl

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const maxDraftsBytes = 256 << 20

var draftsFile = sideFile{suffix: ".drafts.json", infix: ".drafts-", name: "unsent text", limit: maxDraftsBytes}

type wireDraft struct {
	Text   string           `json:"text"`
	Paths  []string         `json:"paths,omitempty"`
	Pastes []wireDraftPaste `json:"pastes,omitempty"`
	Images []wireDraftImage `json:"images,omitempty"`
}

type wireDraftPaste struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type wireDraftImage struct {
	Label     string `json:"label"`
	Number    int    `json:"number"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	SourceSum string `json:"source_sum,omitempty"`
	Data      []byte `json:"data"`
}

func (s *Store) Drafts(sessionID string) ([]domain.Draft, error) {
	text, err := s.readSideFile(draftsFile, sessionID)
	if err != nil || text == "" {
		return nil, err
	}
	var wire []wireDraft
	if err := json.Unmarshal([]byte(text), &wire, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("read the unsent text of session %s: %w", sessionID, err)
	}
	drafts := make([]domain.Draft, 0, len(wire))
	for _, w := range wire {
		d := domain.Draft{Text: w.Text, Paths: w.Paths}
		for _, p := range w.Pastes {
			d.Pastes = append(d.Pastes, domain.DraftPaste(p))
		}
		for _, i := range w.Images {
			d.Images = append(d.Images, domain.DraftImage{Label: i.Label, Image: conversation.Image{
				Name: i.Name, MediaType: i.MediaType, Data: i.Data, Number: i.Number, SourceSum: i.SourceSum,
			}})
		}
		drafts = append(drafts, d)
	}
	return drafts, nil
}

func (s *Store) SetDrafts(sessionID string, drafts []domain.Draft) error {
	path, err := s.sidePath(draftsFile, sessionID)
	if err != nil {
		return err
	}
	if len(drafts) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete the unsent text of session %s: %w", sessionID, err)
		}
		return nil
	}
	if saved, err := s.Exists(sessionID); err != nil || !saved {
		return err
	}
	wire := make([]wireDraft, 0, len(drafts))
	for _, d := range drafts {
		w := wireDraft{Text: d.Text, Paths: d.Paths}
		for _, p := range d.Pastes {
			w.Pastes = append(w.Pastes, wireDraftPaste(p))
		}
		for _, i := range d.Images {
			w.Images = append(w.Images, wireDraftImage{
				Label: i.Label, Number: i.Image.Number, Name: i.Image.Name, MediaType: i.Image.MediaType, SourceSum: i.Image.SourceSum, Data: i.Image.Data,
			})
		}
		wire = append(wire, w)
	}
	text, err := json.Marshal(wire)
	if err != nil {
		return fmt.Errorf("write the unsent text of session %s: %w", sessionID, err)
	}
	if len(text) > maxDraftsBytes {
		return fmt.Errorf("the unsent text of session %s is over %d MiB, so it isn't kept", sessionID, maxDraftsBytes>>20)
	}
	return s.writeSideFile(draftsFile, sessionID, string(text))
}
