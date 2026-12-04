package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Locations are reconstructed from the existing session records. They aren't
// another history store and never survive a failed turn on their own.
type pdfLocations struct {
	documentID string
	byRef      map[string]PDFLocation
}

func newPDFLocations(documentID string, histories ...[]ChatMessageRecord) *pdfLocations {
	locations := &pdfLocations{documentID: documentID, byRef: make(map[string]PDFLocation)}
	for _, messages := range histories {
		for _, message := range messages {
			for _, source := range message.PDFSources {
				if source.DocumentID != documentID {
					continue
				}
				locations.remember(PDFLocation{PDFRegion: source.PDFRegion, DocumentID: documentID})
				for _, adjacent := range []*PDFLocation{source.Before, source.After} {
					if adjacent != nil && adjacent.DocumentID == documentID {
						locations.remember(*adjacent)
					}
				}
			}
		}
	}
	return locations
}

func (p *pdfLocations) remember(location PDFLocation) PDFLocation {
	location.DocumentID = p.documentID
	location.Ref = ""
	encoded, _ := json.Marshal(location)
	digest := sha256.Sum256(encoded)
	location.Ref = "pdf_" + hex.EncodeToString(digest[:12])
	p.byRef[location.Ref] = location
	return location
}

type pdfContextExcerpt struct {
	SourceType    string      `json:"sourceType,omitempty"`
	ID            string      `json:"id"`
	Ref           string      `json:"ref"`
	Page          int         `json:"page"`
	Text          string      `json:"text"`
	Part          string      `json:"part,omitempty"`
	Layout        string      `json:"layout,omitempty"`
	Offset        *int        `json:"offset,omitempty"`
	NextOffset    *int        `json:"nextOffset,omitempty"`
	BlockID       string      `json:"blockId,omitempty"`
	Label         string      `json:"label,omitempty"`
	Region        string      `json:"region,omitempty"`
	Kind          string      `json:"kind,omitempty"`
	Bounds        *[4]float64 `json:"bounds,omitempty"`
	BeforeBlockID string      `json:"beforeBlockId,omitempty"`
	AfterBlockID  string      `json:"afterBlockId,omitempty"`
	BeforeRef     string      `json:"beforeRef,omitempty"`
	AfterRef      string      `json:"afterRef,omitempty"`
	Truncated     bool        `json:"truncated,omitempty"`
	Uncertain     bool        `json:"uncertain,omitempty"`
	Notice        string      `json:"notice,omitempty"`
}

func (p *pdfLocations) addSources(input []PDFSource, offset, characterLimit int) (string, []PDFSource) {
	var excerpts []pdfContextExcerpt
	var saved []PDFSource
	remaining := characterLimit
	for index, source := range input {
		if source.Page < 1 {
			continue
		}
		location := p.remember(PDFLocation{PDFRegion: source.PDFRegion})
		source.Ref, source.DocumentID = location.Ref, location.DocumentID
		source.ID = fmt.Sprintf("S%d", offset+len(saved)+1)
		for _, adjacent := range []*PDFLocation{source.Before, source.After} {
			if adjacent != nil {
				*adjacent = p.remember(*adjacent)
			}
		}
		text := []rune(source.Text)
		if len(text) > remaining {
			// The frontend normally returns whole resumable blocks under this
			// limit. Preserve the location of an omitted block if it doesn't.
			if len(excerpts) > 0 {
				last := len(excerpts) - 1
				excerpts[last].Truncated = true
				excerpts[last].AfterRef = location.Ref
				saved[last].Truncated = true
				saved[last].After = &location
				break
			}
			text = text[:remaining]
			source.Truncated = true
			if source.Part != "" {
				next := len(text)
				if source.Offset != nil {
					next += *source.Offset
				}
				source.NextOffset = &next
			}
			source.Notice = fmt.Sprintf("This source exceeded the text limit; only its first %d characters are included.", characterLimit)
		}
		remaining -= len(text)
		excerpt := pdfContextExcerpt{SourceType: source.SourceType, ID: source.ID, Ref: source.Ref, Page: source.Page, Text: string(text),
			Truncated: source.Truncated, Uncertain: source.Uncertain, Notice: source.Notice,
			Part: source.Part, Layout: source.Layout, Offset: source.Offset, NextOffset: source.NextOffset,
			BlockID: source.BlockID, Label: source.Label, Region: source.Region, Kind: source.Kind, Bounds: source.Bounds,
			BeforeBlockID: source.BeforeBlockID, AfterBlockID: source.AfterBlockID}
		if strings.TrimSpace(excerpt.Text) == "" {
			excerpt.Notice = "No extractable text at this location. " + excerpt.Notice
		}
		if source.Before != nil {
			excerpt.BeforeRef = source.Before.Ref
		}
		if source.After != nil {
			excerpt.AfterRef = source.After.Ref
		}
		source.Text = ""
		excerpts = append(excerpts, excerpt)
		saved = append(saved, source)
		if remaining == 0 && index+1 < len(input) {
			next := p.remember(PDFLocation{PDFRegion: input[index+1].PDFRegion})
			saved[len(saved)-1].After = &next
			saved[len(saved)-1].Truncated = true
			excerpts[len(excerpts)-1].AfterRef = next.Ref
			excerpts[len(excerpts)-1].Truncated = true
			break
		}
	}
	encoded, _ := json.Marshal(struct {
		Sources []pdfContextExcerpt `json:"sources"`
	}{Sources: excerpts})
	return string(encoded), saved
}

func (p *pdfLocations) contextArguments(raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		Ref    string `json:"ref"`
		Before *int   `json:"before"`
		After  *int   `json:"after"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid context arguments")
	}
	location, ok := p.byRef[args.Ref]
	if !ok || len(location.Rects) == 0 {
		return nil, fmt.Errorf("unknown PDF location; select text or search_pdf to obtain a ref")
	}
	before, after := 1, 1
	if args.Before != nil {
		before = *args.Before
	}
	if args.After != nil {
		after = *args.After
	}
	if before < 0 || before > 3 || after < 0 || after > 3 {
		return nil, fmt.Errorf("before and after must be integers from 0 to 3")
	}
	return json.Marshal(struct {
		Location PDFLocation `json:"location"`
		Before   int         `json:"before"`
		After    int         `json:"after"`
	}{location, before, after})
}

// Structure previews are kept in llmkit's ordinary tool history. They do not
// create citation chips; citations belong to text actually read from a block.
func encodePDFStructures(input []PDFPageStructure) string {
	type blockView struct {
		BlockID   string      `json:"blockId"`
		Label     string      `json:"label"`
		Region    string      `json:"region"`
		Kind      string      `json:"kind"`
		Bounds    *[4]float64 `json:"bounds"`
		Preview   string      `json:"preview"`
		Uncertain bool        `json:"uncertain,omitempty"`
	}
	type pageView struct {
		Page        int         `json:"page"`
		Version     string      `json:"version"`
		Bounds      [4]float64  `json:"bounds"`
		Blocks      []blockView `json:"blocks"`
		Start       int         `json:"start"`
		TotalBlocks int         `json:"totalBlocks"`
		NextCursor  *int        `json:"nextCursor,omitempty"`
		Notice      string      `json:"notice,omitempty"`
	}
	pages := make([]pageView, 0, len(input))
	for _, page := range input[:min(len(input), 8)] {
		if page.Page < 1 {
			continue
		}
		blocks := make([]blockView, 0, min(len(page.Blocks), 24))
		for _, block := range page.Blocks[:min(len(page.Blocks), 24)] {
			text := []rune(block.Text)
			blocks = append(blocks, blockView{block.BlockID, block.Label, block.Region, block.Kind, block.Bounds, string(text[:min(len(text), 100)]), block.Uncertain})
		}
		pages = append(pages, pageView{page.Page, page.Version, page.Bounds, blocks, page.Start, page.TotalBlocks, page.NextCursor, page.Notice})
	}
	encoded, _ := json.Marshal(struct {
		Structures []pageView `json:"structures"`
	}{pages})
	return string(encoded)
}
