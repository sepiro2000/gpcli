package cli

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"
)

func sampleImage(t *testing.T, name string, w, h int, shade uint8, alpha bool) []byte {
	t.Helper()
	pixels := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.NRGBA{shade, 10, 60, 255}), image.Point{}, draw.Src)
	if alpha {
		pixels.SetNRGBA(1, 1, color.NRGBA{64, 128, 255, 0})
	}
	var buf bytes.Buffer
	var err error
	if strings.HasSuffix(name, ".jpg") {
		err = jpeg.Encode(&buf, pixels, nil)
	} else {
		err = png.Encode(&buf, pixels)
	}
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, name, buf.Bytes())
	return buf.Bytes()
}

func assets(t *testing.T) {
	t.Helper()
	sampleImage(t, "store/ko-KR/icon.png", 512, 512, 1, true)
	sampleImage(t, "store/ko-KR/featureGraphic.png", 1024, 500, 2, false)
	sampleImage(t, "store/ko-KR/phoneScreenshots/10.jpg", 360, 720, 3, false)
	sampleImage(t, "store/ko-KR/phoneScreenshots/2.png", 360, 720, 4, false)
	putFile(t, "store/ko-KR/phoneScreenshots/.hidden", []byte("ignored"))
}

func TestPreparedImagesAndOrder(t *testing.T) {
	h := newHarness(t)
	t.Setenv("PATH", "")
	assets(t)
	p := h.ok("plan", "--package", testPackage, "--assets", "store")
	sets := rows(p, "images")
	match(t, len(sets), 3)
	match(t, sets[2]["type"], "phoneScreenshots")
	files := rows(sets[2], "files")
	two, ten := "store/ko-KR/phoneScreenshots/2.png", "store/ko-KR/phoneScreenshots/10.jpg"
	match(t, files[0]["file"], two)
	match(t, files[1]["file"], ten)
	for _, file := range files {
		source := readBytes(t, str(file, "file"))
		match(t, file["sha256"], hashBytes(source))
		match(t, file["size"], float64(len(source)))
		if _, ok := file["prepare"]; ok {
			t.Fatal("image was converted without opt-in")
		}
	}
	args := []string{"--package", testPackage, "--language", "ko-KR", "--type", "phoneScreenshots", "--file", ten, "--file", two}
	direct := h.ok(append([]string{"plan"}, args...)...)
	ordered := rows(rows(direct, "images")[0], "files")
	match(t, ordered[0]["file"], ten)
	match(t, ordered[1]["file"], two)
	h.ok(append([]string{"init", "--metadata-only"}, args...)...)
	match(t, h.ok("plan"), direct)
	_, out, _ := h.invoke(t.Context(), "", true, append([]string{"plan"}, args...)...)
	contains(t, out, "1. "+ten, "2. "+two)
	h.failure(2, "INVALID_INPUT", append(append([]string{"plan"}, args...), "--file", ten)...)
	putFile(t, "store/ko-KR/phoneScreenshots/3.png", readBytes(t, two))
	h.failure(2, "INVALID_INPUT", "plan", "--package", testPackage, "--assets", "store")
	putFile(t, "store/ko-KR/wrong.png", readBytes(t, two))
	h.failure(2, "INVALID_INPUT", "plan", "--package", testPackage, "--assets", "store")
	if err := os.MkdirAll("empty/ko-KR/phoneScreenshots", 0700); err != nil {
		t.Fatal(err)
	}
	h.failure(2, "INVALID_INPUT", "plan", "--package", testPackage, "--assets", "empty")
}

func TestImageRulesAndConversion(t *testing.T) {
	h := newHarness(t)
	original := sampleImage(t, "input.png", 720, 1100, 85, false)
	check := []string{"image", "--type", "icon", "--file", "input.png"}
	h.failure(2, "INVALID_INPUT", check...)
	converted := h.ok(append(check, "--out", "icon.png")...)
	match(t, converted["width"], float64(512))
	match(t, readBytes(t, "icon.png")[25], byte(6))
	match(t, readBytes(t, "input.png"), original)
	direct := h.ok("image", "--type", "icon", "--file", "icon.png")
	match(t, direct["sha256"], converted["sha256"])
	h.failure(4, "FILE_EXISTS", append(check, "--out", "icon.png")...)
	h.failure(2, "INVALID_INPUT", append(check, "--out", "wrong.jpg")...)
	h.failure(2, "INVALID_INPUT", "image", "--type", "phoneScreenshots", "--file", "icon.png")
	h.failure(2, "INVALID_INPUT", "image", "--type", "unknown", "--file", "icon.png")
	sampleImage(t, "alpha.png", 720, 1100, 136, true)
	res := h.ok("image", "--type", "phoneScreenshots", "--file", "alpha.png", "--out", "flat.png")
	match(t, res["height"], float64(1100))
	flat := readBytes(t, "flat.png")
	match(t, flat[25], byte(2))
	decoded, err := png.Decode(bytes.NewReader(flat))
	if err != nil {
		t.Fatal(err)
	}
	match(t, color.NRGBAModel.Convert(decoded.At(1, 1)), color.NRGBA{255, 255, 255, 255})
	putFile(t, "bad.png", flat[:len(flat)-50])
	h.failure(2, "INVALID_IMAGE", "image", "--type", "phoneScreenshots", "--file", "bad.png")
	sampleImage(t, "rgb.png", 512, 512, 85, false)
	h.failure(2, "INVALID_INPUT", "image", "--type", "icon", "--file", "rgb.png")
	for _, test := range []struct {
		kind string
		w, h int
		ok   bool
	}{
		{"tvScreenshots", 3840, 320, true}, {"phoneScreenshots", 3840, 320, false},
		{"phoneScreenshots", 320, 736, true}, {"phoneScreenshots", 320, 737, false},
		{"wearScreenshots", 383, 383, false}, {"wearScreenshots", 384, 384, true}, {"wearScreenshots", 400, 500, false},
		{"sevenInchScreenshots", 319, 480, false}, {"tenInchScreenshots", 3841, 3841, false},
		{"featureGraphic", 1024, 500, true}, {"tvBanner", 1280, 720, true},
	} {
		if (checkPixels(test.kind, "input", test.w, test.h) == nil) != test.ok {
			t.Error(test)
		}
	}
}

func TestApplyEXIFOnlyWhenRequested(t *testing.T) {
	h := newHarness(t)
	src := sampleImage(t, "photo.jpg", 720, 360, 30, false)
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	data := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	data = append(data, src[2:]...)
	putFile(t, "rotated.jpg", data)
	h.failure(2, "INVALID_INPUT", "image", "--type", "phoneScreenshots", "--file", "rotated.jpg")
	info := h.ok("image", "--type", "phoneScreenshots", "--file", "rotated.jpg", "--out", "corrected.png")
	match(t, info["width"], float64(360))
	match(t, info["height"], float64(720))
	match(t, readBytes(t, "rotated.jpg"), data)
	putFile(t, "store/en-US/phoneScreenshots/01.jpg", data)
	p := h.ok("plan", "--package", testPackage, "--assets", "store", "--prepare-images")
	first := rows(rows(p, "images")[0], "files")[0]
	match(t, first["sha256"], info["sha256"])
	match(t, first["prepare"], true)
}
