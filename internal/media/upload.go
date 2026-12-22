package media

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/julianbrasse/frequency/internal/model"
)

const MaxUploadBytes = 10 << 20 // 10 MB

// Processor validates uploads, computes SHA-256 & 64-bit perceptual dHash,
// strips EXIF metadata via stdlib image re-encoding, and stores files safely.
type Processor struct {
	uploadDir string
}

func NewProcessor(uploadDir string) (*Processor, error) {
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		return nil, fmt.Errorf("create upload dir: %w", err)
	}
	return &Processor{uploadDir: uploadDir}, nil
}

// Process validates raw uploaded bytes, computes SHA-256 + dHash, strips EXIF if requested, and writes to disk.
func (p *Processor) Process(r io.Reader, captureMode string, stripMetadata bool) (model.MediaAttachment, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return model.MediaAttachment{}, fmt.Errorf("read upload: %w", err)
	}
	if len(raw) == 0 {
		return model.MediaAttachment{}, fmt.Errorf("empty file")
	}
	if len(raw) > MaxUploadBytes {
		return model.MediaAttachment{}, fmt.Errorf("file exceeds 10 MB limit")
	}

	mime := http.DetectContentType(raw)
	sum := sha256.Sum256(raw)
	shaHex := hex.EncodeToString(sum[:])

	idBytes := make([]byte, 8)
	_, _ = rand.Read(idBytes)
	mediaID := "med_" + hex.EncodeToString(idBytes)

	if captureMode != "IN_APP" {
		captureMode = "EXTERNAL_UPLOAD"
	}

	var ext, kind, dhashHex string
	outBytes := raw
	stripped := false

	switch mime {
	case "image/jpeg", "image/png":
		kind = "IMAGE"
		img, format, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return model.MediaAttachment{}, fmt.Errorf("invalid image: %w", err)
		}
		dhashHex = computeDHash(img)

		if stripMetadata {
			var buf bytes.Buffer
			if format == "png" {
				err = png.Encode(&buf, img)
				ext = ".png"
			} else {
				err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 86})
				ext = ".jpg"
			}
			if err != nil {
				return model.MediaAttachment{}, fmt.Errorf("re-encode image: %w", err)
			}
			outBytes = buf.Bytes()
			stripped = true
		} else if format == "png" {
			ext = ".png"
		} else {
			ext = ".jpg"
		}
	case "application/pdf":
		kind = "DOCUMENT"
		ext = ".pdf"
	default:
		return model.MediaAttachment{}, fmt.Errorf("unsupported file type %q (allowed: JPEG, PNG, PDF)", mime)
	}

	filename := mediaID + ext
	if err := os.WriteFile(filepath.Join(p.uploadDir, filename), outBytes, 0o644); err != nil {
		return model.MediaAttachment{}, fmt.Errorf("save media: %w", err)
	}

	return model.MediaAttachment{
		ID:             mediaID,
		Kind:           kind,
		URL:            "/uploads/" + filename,
		MimeType:       mime,
		OriginalSHA256: shaHex,
		DHash:          dhashHex,
		MetadataStrip:  stripped,
		CaptureMode:    captureMode,
	}, nil
}

// computeDHash computes a 64-bit difference hash (9x8 grayscale luminance gradient)
// using pure Go stdlib image decoding (zero external CV dependencies).
func computeDHash(img image.Image) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 9 || h < 8 {
		return ""
	}

	var gray [8][9]uint32
	for y := 0; y < 8; y++ {
		sy := b.Min.Y + (y*h)/8
		for x := 0; x < 9; x++ {
			sx := b.Min.X + (x*w)/9
			r, g, bl, _ := img.At(sx, sy).RGBA()
			gray[y][x] = (299*r + 587*g + 114*bl) / 1000
		}
	}

	var hash uint64
	var bit uint
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			if gray[y][x] > gray[y][x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return fmt.Sprintf("%016x", hash)
}
