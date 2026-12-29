package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var imageTypes = []string{
	"icon", "featureGraphic", "tvBanner", "phoneScreenshots", "sevenInchScreenshots",
	"tenInchScreenshots", "wearScreenshots", "tvScreenshots",
}

var fixedSizes = map[string]image.Point{
	"icon":           {X: 512, Y: 512},
	"featureGraphic": {X: 1024, Y: 500},
	"tvBanner":       {X: 1280, Y: 720},
}

func screenshot(kind string) bool { return strings.HasSuffix(kind, "Screenshots") }
func imageLimit(kind string) int64 {
	if kind == "icon" {
		return mib
	}
	if screenshot(kind) {
		return 8 * mib
	}
	return 15 * mib
}

type imageSource struct {
	File    string `json:"file"`
	Prepare bool   `json:"prepare,omitempty"`
	AI      *bool  `json:"aiGenerated,omitempty"`
}

type imageList []imageSource

func (l *imageList) UnmarshalJSON(b []byte) error {
	var parts []json.RawMessage
	if b[0] == '[' {
		if err := json.Unmarshal(b, &parts); err != nil {
			return err
		}
	} else {
		parts = []json.RawMessage{b}
	}
	*l = make(imageList, len(parts))
	for i, p := range parts {
		var dst any = &(*l)[i]
		if p[0] == '"' {
			dst = &(*l)[i].File
		}
		if err := json.Unmarshal(p, dst); err != nil {
			return err
		}
	}
	return nil
}

type plannedImage struct {
	FileInfo
	Width   int   `json:"width"`
	Height  int   `json:"height"`
	Prepare bool  `json:"prepare,omitempty"`
	AI      *bool `json:"aiGenerated,omitempty"`
}

func checkPixels(kind, file string, w, h int) error {
	if fixed, ok := fixedSizes[kind]; ok {
		if w != fixed.X || h != fixed.Y {
			return invalid(file, fmt.Sprintf("%s must be %d × %d px.", kind, fixed.X, fixed.Y))
		}
		return nil
	}
	short, long := min(w, h), max(w, h)
	if short < 320 || long > 3840 {
		return invalid(file, "Screenshots must be 320–3840 px on each side.")
	}
	if kind == "wearScreenshots" && (w != h || w < 384) {
		return invalid(file, "Wear OS screenshots must be square and at least 384 px.")
	}
	if kind != "tvScreenshots" && long*10 > short*23 {
		return invalid(file, "Screenshot aspect ratio exceeds 2.3:1.")
	}
	return nil
}

// The PNG encoder normally drops the alpha channel of fully opaque icons.
// Play requires a 32-bit icon even when every alpha value is 255.
type alphaPNG struct{ *image.NRGBA }

func (alphaPNG) Opaque() bool { return false }

func prepareImage(src image.Image, kind string) ([]byte, string, error) {
	rect := src.Bounds()
	w, h := rect.Dx(), rect.Dy()
	if fixed, ok := fixedSizes[kind]; ok {
		w, h = fixed.X, fixed.Y
		if rect.Dx()*h > rect.Dy()*w {
			width := max(1, rect.Dy()*w/h)
			rect.Min.X += (rect.Dx() - width) / 2
			rect.Max.X = rect.Min.X + width
		} else {
			height := max(1, rect.Dx()*h/w)
			rect.Min.Y += (rect.Dy() - height) / 2
			rect.Max.Y = rect.Min.Y + height
		}
	} else if span := max(w, h); span > 3840 {
		scale := 3840 / float64(span)
		w, h = int(math.Round(float64(w)*scale)), int(math.Round(float64(h)*scale))
	}
	if w <= 0 || h <= 0 {
		return nil, "", invalid("image", "Unsupported image aspect ratio.")
	}
	dest := image.NewNRGBA(image.Rect(0, 0, w, h))
	var output image.Image = dest
	op := draw.Src
	if kind == "icon" {
		output = alphaPNG{dest}
	} else {
		draw.Draw(dest, dest.Bounds(), image.White, image.Point{}, draw.Src)
		op = draw.Over
	}
	if rect.Size() == dest.Bounds().Size() {
		draw.Draw(dest, dest.Bounds(), src, rect.Min, op)
	} else {
		draw.CatmullRom.Scale(dest, dest.Bounds(), src, rect, op, nil)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, output); err != nil {
		return nil, "", err
	}
	if int64(buf.Len()) <= imageLimit(kind) || kind == "icon" {
		return buf.Bytes(), "png", nil
	}
	buf.Reset()
	if err := jpeg.Encode(&buf, dest, &jpeg.Options{Quality: 92}); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "jpeg", nil
}

func imageBytes(root, kind string, s imageSource) (plannedImage, []byte, error) {
	var info plannedImage
	if !slices.Contains(imageTypes, kind) {
		return info, nil, invalid("type", "Unknown Play image type.").with("allowed", imageTypes)
	}
	limit := imageLimit(kind)
	if s.Prepare {
		limit = 64 * mib
	}
	data, err := readFile(resolve(root, s.File), limit)
	if err != nil {
		return info, nil, err
	}
	bad := failure(exitInput, "INVALID_IMAGE", "Could not decode the image.", "Check the image data and dimensions (maximum 40 megapixels).").with("file", s.File).with("type", kind)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return info, nil, bad
	}
	orientation, alpha, ok := imageMetadata(data, format)
	if !ok {
		return info, nil, failure(exitInput, "INVALID_IMAGE", "Corrupt or animated image.", "Supply one complete still image.").with("file", s.File).with("type", kind)
	}
	if format != "png" && format != "jpeg" && !(format == "webp" && s.Prepare) {
		return info, nil, invalid(s.File, "Supply a single PNG or JPEG. WebP requires prepare.")
	}
	if !s.Prepare {
		if orientation != 1 {
			return info, nil, invalid(s.File, "Rotate the image pixels or enable prepare to apply EXIF orientation.")
		}
		if err := checkPixels(kind, s.File, cfg.Width, cfg.Height); err != nil {
			return info, nil, err
		}
	}
	// Decode all pixels so corrupt or truncated files fail before an edit opens.
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return info, nil, bad
	}
	if s.Prepare {
		data, format, err = prepareImage(orient(decoded, orientation), kind)
		if err != nil {
			return info, nil, err
		}
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return info, nil, bad
		}
		if err := checkPixels(kind, s.File, cfg.Width, cfg.Height); err != nil {
			return info, nil, err
		}
		alpha = kind == "icon"
	}
	if kind == "icon" {
		if format != "png" || data[24] != 8 || data[25] != 6 {
			return info, nil, invalid(s.File, "Icon must be a 32-bit RGBA PNG.")
		}
	} else if format == "png" && (data[24] != 8 || data[25] != 2 || alpha) {
		return info, nil, invalid(s.File, "Use a JPEG or a 24-bit RGB PNG without alpha.")
	}
	if int64(len(data)) > imageLimit(kind) {
		return info, nil, invalid(s.File, "Prepared image exceeds the file size limit.")
	}
	info = plannedImage{FileInfo: FileInfo{s.File, int64(len(data)), hashBytes(data), "image/" + format}, Width: cfg.Width, Height: cfg.Height, Prepare: s.Prepare, AI: s.AI}
	return info, data, nil
}
