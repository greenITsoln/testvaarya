package support

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

func validateCreate(source string, in CreateInput) error {
	fields := map[string]string{}
	if !validCategory(strings.TrimSpace(in.Category)) {
		fields["category"] = "Choose a topic."
	}
	if len(strings.TrimSpace(in.Message)) < 10 {
		fields["message"] = "Tell us what happened in at least 10 characters."
	}
	if source == SourcePublic {
		if strings.TrimSpace(in.Name) == "" {
			fields["name"] = "Enter your name."
		}
		if strings.TrimSpace(in.Email) == "" || !strings.Contains(in.Email, "@") {
			fields["email"] = "Enter a valid email address."
		}
	}
	if len(fields) > 0 {
		return &platform.ValidationError{Fields: fields}
	}
	return nil
}

// ValidateAttachments checks optional evidence photos.
func ValidateAttachments(declared []string, bodies [][]byte) ([]AttachmentInput, error) {
	if len(bodies) > MaxAttachments {
		return nil, &platform.ValidationError{Fields: map[string]string{"photos": "You can attach up to 5 photos."}}
	}
	out := make([]AttachmentInput, 0, len(bodies))
	for i, body := range bodies {
		if int64(len(body)) > MaxPhotoBytes {
			return nil, &platform.ValidationError{Fields: map[string]string{"photos": "Each photo must be 2 MB or smaller."}}
		}
		sniffed, ok := files.Sniff(body)
		if !ok {
			return nil, &platform.ValidationError{Fields: map[string]string{"photos": "Use PNG, JPEG or WebP photos only."}}
		}
		if i < len(declared) && declared[i] != "" {
			decl := strings.TrimSpace(strings.Split(declared[i], ";")[0])
			if decl != "" && decl != "application/octet-stream" && !strings.EqualFold(decl, sniffed) {
				return nil, &platform.ValidationError{Fields: map[string]string{"photos": "A photo file type does not match its contents."}}
			}
		}
		sum := sha256.Sum256(body)
		out = append(out, AttachmentInput{
			ContentType: sniffed,
			Body:        body,
			SHA256:      hex.EncodeToString(sum[:]),
		})
	}
	return out, nil
}