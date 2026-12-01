package export

// BlockKind identifies a structured content element serialized for DOCX export.
type BlockKind string

const (
	BlockHeading    BlockKind = "heading"
	BlockParagraph  BlockKind = "paragraph"
	BlockList       BlockKind = "list"
	BlockCode       BlockKind = "code"
	BlockTable      BlockKind = "table"
	BlockBlockquote BlockKind = "blockquote"
	BlockImagePNG   BlockKind = "image_png"
)

// TextRun represents an inline formatted span inside a paragraph, blockquote, or list item.
type TextRun struct {
	Text        string `json:"text"`
	Bold        bool   `json:"bold,omitempty"`
	Italic      bool   `json:"italic,omitempty"`
	Code        bool   `json:"code,omitempty"`
	Strike      bool   `json:"strike,omitempty"`
	MathTex     string `json:"mathTex,omitempty"`
	MathDisplay bool   `json:"mathDisplay,omitempty"`
}

// ListItem represents a single list item with nesting depth, ordering, and inline runs.
type ListItem struct {
	Text    string    `json:"text,omitempty"`
	Runs    []TextRun `json:"runs,omitempty"`
	Depth   int       `json:"depth,omitempty"`
	Ordered bool      `json:"ordered,omitempty"`
	Index   int       `json:"index,omitempty"`
}

// ExportBlock represents a single structural element inside an exported document.
type ExportBlock struct {
	Kind          BlockKind   `json:"kind"`
	Level         int         `json:"level,omitempty"`
	Text          string      `json:"text,omitempty"`
	Runs          []TextRun   `json:"runs,omitempty"`
	Language      string      `json:"language,omitempty"`
	Ordered       bool        `json:"ordered,omitempty"`
	Items         []string    `json:"items,omitempty"`
	ItemRuns      [][]TextRun `json:"itemRuns,omitempty"`
	ListItems     []ListItem  `json:"listItems,omitempty"`
	Rows          [][]string  `json:"rows,omitempty"`
	HasHeader     bool        `json:"hasHeader,omitempty"`
	PNGDataBase64 string      `json:"pngDataBase64,omitempty"`
	Alt           string      `json:"alt,omitempty"`
}

// DocxExportRequest defines inputs for pure-Go OOXML (.docx) generation.
type DocxExportRequest struct {
	Title         string        `json:"title"`
	SuggestedName string        `json:"suggestedName"`
	Blocks        []ExportBlock `json:"blocks"`
}

// ImageFormat restricts raster export formats.
type ImageFormat string

const (
	ImagePNG ImageFormat = "png"
	ImageJPG ImageFormat = "jpg"
)

// ImageExportRequest carries a frontend 2x captured raster image.
type ImageExportRequest struct {
	Format        ImageFormat `json:"format"`
	DataBase64    string      `json:"dataBase64"`
	SuggestedName string      `json:"suggestedName"`
}

// PDFExportRequest carries DOMPurify-sanitized HTML for isolated PDF rendering.
type PDFExportRequest struct {
	Title         string `json:"title"`
	BodyHTML      string `json:"bodyHtml"`
	SuggestedName string `json:"suggestedName"`
}

// ExportResult summarizes the outcome of a user-confirmed export action.
type ExportResult struct {
	SavedPath             string `json:"savedPath"`
	Canceled              bool   `json:"canceled"`
	BytesWritten          int64  `json:"bytesWritten"`
	FallbackPrintRequired bool   `json:"fallbackPrintRequired"`
	Message               string `json:"message,omitempty"`
}

// Capabilities reports locally available export engines and formats.
type Capabilities struct {
	PDFDirectAvailable bool     `json:"pdfDirectAvailable"`
	BrowserName        string   `json:"browserName"`
	BrowserPath        string   `json:"browserPath"`
	Formats            []string `json:"formats"`
}
