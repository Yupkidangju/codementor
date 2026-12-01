package export

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const MaxExportImageBytes = 25 * 1024 * 1024

var (
	pngMagic  = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}

	ErrInvalidImagePayload = errors.New("ERR_EXPORT_INVALID_IMAGE: 유효하지 않은 PNG/JPG 이미지 데이터입니다")
	ErrImageTooLarge       = errors.New("ERR_EXPORT_IMAGE_TOO_LARGE: 내보낼 이미지가 25 MiB 상한을 초과했습니다")
)

// DecodeValidatedImage strips optional base64 data URL prefixes, enforces a 25 MiB cap,
// and verifies PNG or JPEG magic bytes matching the requested ImageFormat.
func DecodeValidatedImage(req ImageExportRequest) ([]byte, string, error) {
	format := ImageFormat(strings.ToLower(strings.TrimSpace(string(req.Format))))
	if format != ImagePNG && format != ImageJPG {
		return nil, "", fmt.Errorf("%w: unsupported image format %q", ErrInvalidImagePayload, req.Format)
	}

	b64 := strings.TrimSpace(req.DataBase64)
	if idx := strings.Index(b64, ";base64,"); idx >= 0 {
		prefix := strings.ToLower(b64[:idx])
		switch format {
		case ImagePNG:
			if !strings.HasPrefix(prefix, "data:image/png") {
				return nil, "", ErrInvalidImagePayload
			}
		case ImageJPG:
			if !strings.HasPrefix(prefix, "data:image/jpeg") && !strings.HasPrefix(prefix, "data:image/jpg") {
				return nil, "", ErrInvalidImagePayload
			}
		}
		b64 = b64[idx+len(";base64,"):]
	}
	if b64 == "" {
		return nil, "", ErrInvalidImagePayload
	}
	// Reject absurdly oversized base64 strings before decoding (> ~34 MiB encoded)
	if len(b64) > (MaxExportImageBytes*4)/3+1024 {
		return nil, "", ErrImageTooLarge
	}

	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", ErrInvalidImagePayload
	}
	if len(raw) == 0 {
		return nil, "", ErrInvalidImagePayload
	}
	if len(raw) > MaxExportImageBytes {
		return nil, "", ErrImageTooLarge
	}

	switch format {
	case ImagePNG:
		if !bytes.HasPrefix(raw, pngMagic) {
			return nil, "", ErrInvalidImagePayload
		}
		return raw, ".png", nil
	case ImageJPG:
		if !bytes.HasPrefix(raw, jpegMagic) {
			return nil, "", ErrInvalidImagePayload
		}
		return raw, ".jpg", nil
	default:
		return nil, "", ErrInvalidImagePayload
	}
}
