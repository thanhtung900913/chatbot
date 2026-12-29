package multimodal

// Supported normalized content part types.
const (
	TypeText          = "text"
	TypeImageURL      = "image_url"
	TypeImageData     = "image_data"
	TypeFileReference = "file_reference"
)

// ContentPart represents a single piece of message content across providers.
type ContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	URL      string `json:"url,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Data     string `json:"data,omitempty"`    // base64-encoded image/file bytes
	FileID   string `json:"file_id,omitempty"` // external file reference
	Filename string `json:"filename,omitempty"`
}

func TextPart(text string) ContentPart {
	return ContentPart{
		Type: TypeText,
		Text: text,
	}
}
