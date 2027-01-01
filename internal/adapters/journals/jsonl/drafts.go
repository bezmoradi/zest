package jsonl

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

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
	Named  []wireDraftImage `json:"named,omitempty"`
	Cut    bool             `json:"cut,omitzero"`
}

type wireDraftPaste struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type wireDraftImage struct {
	Label     string `json:"label"`
	Number    int    `json:"number"`
	Name      string `json:"name"`
	Path      string `json:"path,omitempty"`
	MediaType string `json:"media_type"`
	SourceSum string `json:"source_sum,omitempty"`
	Data      []byte `json:"data"`
}

func (w wireDraft) check() error {
	if w.Text == "" {
		return errors.New("a draft has no text")
	}
	for _, p := range w.Pastes {
		if p.Label == "" || p.Text == "" || !strings.Contains(w.Text, p.Label) {
			return fmt.Errorf("the pasted text %q has no text or no place in its draft", p.Label)
		}
	}
	for _, i := range w.Images {
		if i.incomplete() || !strings.Contains(w.Text, i.Label) {
			return fmt.Errorf("the image %q is incomplete or has no place in its draft", i.Label)
		}
	}
	for _, i := range w.Named {
		if i.incomplete() || i.Path == "" {
			return fmt.Errorf("the image %q that its draft names is incomplete", i.Label)
		}
	}
	return nil
}

func (i wireDraftImage) incomplete() bool {
	return i.Label == "" || i.Number < 1 || i.Name == "" || i.MediaType == "" || len(i.Data) == 0
}

func decodeDrafts(text string) ([]domain.Draft, error) {
	var wire []wireDraft
	if err := json.Unmarshal([]byte(text), &wire, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if len(wire) == 0 {
		return nil, errors.New("it holds no draft")
	}
	drafts := make([]domain.Draft, 0, len(wire))
	for _, w := range wire {
		if err := w.check(); err != nil {
			return nil, err
		}
		d := domain.Draft{Text: w.Text, Paths: w.Paths, Images: draftImages(w.Images), Named: draftImages(w.Named), Cut: w.Cut}
		for _, p := range w.Pastes {
			d.Pastes = append(d.Pastes, domain.DraftPaste(p))
		}
		drafts = append(drafts, d)
	}
	return drafts, nil
}

func draftImages(wire []wireDraftImage) []domain.DraftImage {
	images := make([]domain.DraftImage, 0, len(wire))
	for _, i := range wire {
		images = append(images, domain.DraftImage{Label: i.Label, Image: conversation.Image{
			Name: i.Name, Path: i.Path, MediaType: i.MediaType, Data: i.Data, Number: i.Number, SourceSum: i.SourceSum,
		}})
	}
	return images
}

func wireDraftImages(images []domain.DraftImage) []wireDraftImage {
	wire := make([]wireDraftImage, 0, len(images))
	for _, i := range images {
		wire = append(wire, wireDraftImage{
			Label: i.Label, Number: i.Image.Number, Name: i.Image.Name, Path: i.Image.Path, MediaType: i.Image.MediaType, SourceSum: i.Image.SourceSum, Data: i.Image.Data,
		})
	}
	return wire
}

func (s *Store) Drafts(sessionID string) ([]domain.Draft, error) {
	path, err := s.sidePath(draftsFile, sessionID)
	if err != nil {
		return nil, err
	}
	text, exists, err := s.readSideFile(draftsFile, sessionID)
	if err != nil || !exists {
		return nil, err
	}
	drafts, err := decodeDrafts(text)
	if err != nil {
		return nil, &domain.DamagedDraftsError{Path: path, Err: err}
	}
	return drafts, nil
}

func (s *Store) SetDrafts(sessionID string, drafts []domain.Draft) (bool, error) {
	if len(drafts) == 0 {
		return false, s.removeSideFile(draftsFile, sessionID)
	}
	if saved, err := s.Exists(sessionID); err != nil || !saved {
		return false, err
	}
	wire := make([]wireDraft, 0, len(drafts))
	for _, d := range drafts {
		w := wireDraft{Text: d.Text, Paths: d.Paths, Images: wireDraftImages(d.Images), Named: wireDraftImages(d.Named), Cut: d.Cut}
		for _, p := range d.Pastes {
			w.Pastes = append(w.Pastes, wireDraftPaste(p))
		}
		wire = append(wire, w)
	}
	text, err := json.Marshal(wire)
	if err != nil {
		return false, fmt.Errorf("write the unsent text of session %s: %w", sessionID, err)
	}
	if len(text) > maxDraftsBytes {
		return false, fmt.Errorf("the unsent text of session %s is over %s", sessionID, draftsFile.limitText())
	}
	if err := s.writeSideFile(draftsFile, sessionID, string(text)); err != nil {
		return false, err
	}
	return true, nil
}
