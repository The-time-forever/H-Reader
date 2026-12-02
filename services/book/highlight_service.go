package book

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

type HighlightRect struct {
	PageNum int     `json:"pageNum"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
}

type Highlight struct {
	ID        string          `json:"id"`
	Color     string          `json:"color"`
	CreatedAt int64           `json:"createdAt"`
	Rects     []HighlightRect `json:"rects"`
}

type highlightFile struct {
	Version    int         `json:"version"`
	Highlights []Highlight `json:"highlights"`
}

type HighlightService struct {
	mu sync.Mutex
}

func highlightPath(bookPath string) (string, error) {
	hash, err := CalculateFileHash(bookPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(getAppDataDir(), "highlights_"+hash+".json"), nil
}

func readHighlights(path string) ([]Highlight, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Highlight{}, nil
	}
	if err != nil {
		return nil, err
	}
	var file highlightFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	if file.Version != 1 || file.Highlights == nil {
		return nil, fmt.Errorf("无法读取高亮文件，版本为 %d", file.Version)
	}
	return file.Highlights, nil
}

func writeHighlights(path string, highlights []Highlight) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".highlights-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(highlightFile{Version: 1, Highlights: highlights}), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s *HighlightService) GetHighlights(bookPath string) ([]Highlight, error) {
	path, err := highlightPath(bookPath)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return readHighlights(path)
}

func (s *HighlightService) AddHighlight(bookPath string, rects []HighlightRect) (Highlight, error) {
	if len(rects) == 0 {
		return Highlight{}, errors.New("没有可高亮的文本")
	}
	for _, rect := range rects {
		if !(rect.PageNum > 0 && rect.X >= 0 && rect.Y >= 0 &&
			rect.Width > 0 && rect.Height > 0 &&
			rect.X+rect.Width <= 1.000000001 && rect.Y+rect.Height <= 1.000000001) {
			return Highlight{}, errors.New("无效的高亮坐标")
		}
	}
	path, err := highlightPath(bookPath)
	if err != nil {
		return Highlight{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	highlights, err := readHighlights(path)
	if err != nil {
		return Highlight{}, err
	}
	highlight := Highlight{ID: uuid.NewString(), Color: "yellow", CreatedAt: time.Now().UnixMilli(), Rects: rects}
	if err := writeHighlights(path, append(highlights, highlight)); err != nil {
		return Highlight{}, err
	}
	return highlight, nil
}

func (s *HighlightService) RemoveHighlight(bookPath, id string) error {
	path, err := highlightPath(bookPath)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	highlights, err := readHighlights(path)
	if err != nil {
		return err
	}
	for index, highlight := range highlights {
		if highlight.ID == id {
			return writeHighlights(path, append(highlights[:index], highlights[index+1:]...))
		}
	}
	return nil
}
