package book

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"hreader/services/database"
)

type Note struct {
	SelectionRegions     []SelectionRegion `json:"selectionRegions,omitempty"`
	ID                   string            `json:"id"`
	PageNum              int               `json:"pageNum"`
	X                    float64           `json:"x"`
	Y                    float64           `json:"y"`
	Text                 string            `json:"text"`
	Quote                string            `json:"quote,omitempty"`
	InlineConversationID string            `json:"inlineConversationId,omitempty"`
	CreatedAt            int64             `json:"createdAt"`
	UpdatedAt            int64             `json:"updatedAt"`
}

type NoteService struct{}

func (s *NoteService) GetNotes(bookPath string) ([]Note, error) {
	hash, err := CalculateFileHash(bookPath)
	if err != nil {
		return nil, err
	}
	return database.Records[Note](database.Notes, hash)
}

func (s *NoteService) SaveNote(bookPath string, note Note) (Note, error) {
	if strings.TrimSpace(note.ID) == "" || note.PageNum < 1 ||
		!validNoteCoordinate(note.X) || !validNoteCoordinate(note.Y) {
		return Note{}, errors.New("笔记位置或标识无效")
	}
	hash, err := CalculateFileHash(bookPath)
	if err != nil {
		return Note{}, err
	}
	err = database.ChangeRecord(database.Notes, hash, note.ID, func(raw []byte) (any, error) {
		note.UpdatedAt = time.Now().UnixMilli()
		if raw != nil {
			var existing Note
			if err := json.Unmarshal(raw, &existing); err != nil {
				return nil, fmt.Errorf("读取笔记: %w", err)
			}
			note.CreatedAt = existing.CreatedAt
			note.InlineConversationID = existing.InlineConversationID
			note.SelectionRegions = existing.SelectionRegions
		} else {
			if strings.TrimSpace(note.Text) == "" {
				return nil, errors.New("新笔记正文为空")
			}
			note.CreatedAt = note.UpdatedAt
		}
		return note, nil
	})
	return note, err
}

func validNoteCoordinate(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= 1
}

func (s *NoteService) RemoveNote(bookPath, id string) error {
	hash, err := CalculateFileHash(bookPath)
	if err != nil {
		return err
	}
	return database.ChangeRecord(database.Notes, hash, id, func([]byte) (any, error) { return nil, nil })
}
