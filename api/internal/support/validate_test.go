package support

import (
	"testing"

	"varyaa/api/internal/platform"
)

func TestValidateAttachmentsRejectsTooMany(t *testing.T) {
	bodies := make([][]byte, MaxAttachments+1)
	for i := range bodies {
		bodies[i] = pngBytes()
	}
	if _, err := ValidateAttachments(nil, bodies); err == nil {
		t.Fatal("expected limit error")
	}
}

func TestValidateAttachmentsRejectsOversize(t *testing.T) {
	big := append(pngBytes(), make([]byte, MaxPhotoBytes)...)
	if _, err := ValidateAttachments(nil, [][]byte{big}); err == nil {
		t.Fatal("expected oversize error")
	}
}

func TestValidateAttachmentsAcceptsWebP(t *testing.T) {
	body := append([]byte("RIFF"), make([]byte, 4)...)
	body = append(body, []byte("WEBP")...)
	body = append(body, make([]byte, 8)...)
	got, err := ValidateAttachments([]string{"image/webp"}, [][]byte{body})
	if err != nil || len(got) != 1 || got[0].ContentType != "image/webp" {
		t.Fatalf("webp %#v %v", got, err)
	}
}

func TestValidateCreateRequiresTopicAndMessage(t *testing.T) {
	err := validateCreate(SourceHR, CreateInput{})
	if err == nil {
		t.Fatal("expected validation")
	}
	ve, ok := err.(*platform.ValidationError)
	if !ok || ve.Fields["category"] == "" || ve.Fields["message"] == "" {
		t.Fatalf("fields %#v %T", ve, err)
	}
}

func pngBytes() []byte {
	return []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
}