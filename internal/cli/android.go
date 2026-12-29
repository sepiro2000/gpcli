package cli

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const androidNamespace = "http://schemas.android.com/apk/res/android"

var badXML = errors.New("invalid compiled Android XML")
var signatureEntry = regexp.MustCompile(`(?i)^META-INF/([^/]+)\.(SF|RSA|DSA|EC)$`)

type artifact struct {
	FileInfo
	Kind        string   `json:"kind"`
	Package     string   `json:"packageName"`
	Code        string   `json:"versionCode"`
	Name        string   `json:"versionName,omitempty"`
	Target      string   `json:"targetSdk,omitempty"`
	Debug       bool     `json:"debuggable"`
	Permissions []string `json:"permissions"`
	Marker      *string  `json:"signingMarker"`
}

type element struct {
	tag   string
	attrs map[string]string
}

func metadata(el []element, output *artifact) error {
	if len(el) == 0 || el[0].tag != "manifest" {
		return badXML
	}
	root := el[0].attrs
	output.Package = root["package"]
	output.Name = root["versionName"]
	output.Code = root["versionCode"]
	if !validPackage(output.Package) || !validVersion(output.Code) {
		return badXML
	}
	permissions := map[string]bool{}
	for _, e := range el[1:] {
		switch e.tag {
		case "uses-sdk":
			output.Target = e.attrs["targetSdkVersion"]
		case "application":
			switch e.attrs["debuggable"] {
			case "1", "4294967295", "true", "-1":
				output.Debug = true
			}
		case "manifest":
			return badXML
		default:
			if strings.HasPrefix(e.tag, "uses-permission") && e.attrs["name"] != "" {
				permissions[e.attrs["name"]] = true
			}
		}
	}
	output.Permissions = append([]string{}, sorted(permissions)...)
	return nil
}

// APK signature schemes v2 and later carry a signing block immediately
// before the central directory. This is a marker, not proof of key ownership.
func hasSigningBlock(f *os.File, size int64) bool {
	tail := make([]byte, min(size, 65535+22))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil {
		return false
	}
	for i := len(tail) - 22; i >= 0; i-- {
		if tail[i] != 'P' || !bytes.Equal(tail[i:i+4], []byte("PK\x05\x06")) {
			continue
		}
		if i+22+int(binary.LittleEndian.Uint16(tail[i+20:])) != len(tail) {
			continue
		}
		offset := int64(binary.LittleEndian.Uint32(tail[i+16:]))
		if offset < 24 || offset > size {
			return false
		}
		var footer [24]byte
		if _, err := f.ReadAt(footer[:], offset-24); err != nil {
			return false
		}
		blockSize := binary.LittleEndian.Uint64(footer[:8])
		if string(footer[8:]) != "APK Sig Block 42" || blockSize < 24 || blockSize > uint64(offset)-8 {
			return false
		}
		var header [8]byte
		_, err := f.ReadAt(header[:], offset-int64(blockSize)-8)
		return err == nil && binary.LittleEndian.Uint64(header[:]) == blockSize
	}
	return false
}

func inspectArchive(f *os.File, size int64, out *artifact) error {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return err
	}
	key := "AndroidManifest.xml"
	if out.Kind == "aab" {
		key = "base/manifest/AndroidManifest.xml"
	}
	var entry *zip.File
	config := false
	signatures := map[string]uint8{}
	for _, e := range z.File {
		switch e.Name {
		case key:
			if entry != nil {
				return invalid(out.File, "Duplicate AndroidManifest.xml.")
			}
			entry = e
		case "BundleConfig.pb":
			config = true
		}
		if name := signatureEntry.FindStringSubmatch(e.Name); name != nil {
			id := strings.ToUpper(name[1])
			if strings.EqualFold(name[2], "SF") {
				signatures[id] |= 1
			} else {
				signatures[id] |= 2
			}
		}
	}
	if entry == nil || out.Kind == "aab" && !config {
		return invalid(out.File, "Missing "+key+" or BundleConfig.pb.")
	}
	const maxXML = 16 * mib
	if entry.UncompressedSize64 > uint64(maxXML) || entry.Flags&1 != 0 {
		return badXML
	}
	reader, err := entry.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	content, err := io.ReadAll(io.LimitReader(reader, maxXML+1))
	if err != nil || int64(len(content)) > maxXML || uint64(len(content)) != entry.UncompressedSize64 {
		return badXML
	}
	var elements []element
	if out.Kind == "apk" {
		elements, err = apkElements(content)
	} else {
		elements, err = bundleElements(content)
	}
	if err != nil {
		return err
	}
	marker := ""
	if out.Kind == "apk" && hasSigningBlock(f, size) {
		marker = "apkSigningBlock"
	} else {
		for _, v := range signatures {
			if v == 3 {
				marker = "jar"
				break
			}
		}
	}
	if marker != "" {
		out.Marker = &marker
	}
	return metadata(elements, out)
}

type artifactMode int

const (
	releaseBuild artifactMode = iota
	inspectOnly
	internalSharing
)

func inspectArtifact(root, file, pkg string, mode artifactMode) (artifact, error) {
	kind := strings.ToLower(strings.TrimPrefix(filepath.Ext(file), "."))
	out := artifact{Kind: kind}
	out.File = file
	var limit int64
	switch kind {
	case "aab":
		limit = 50 << 30
		if mode == internalSharing {
			limit = 10 << 30
		}
		out.MIME = octets
	case "apk":
		limit = 10 << 30
		if mode == internalSharing {
			limit = 1 << 30
		}
		out.MIME = "application/vnd.android.package-archive"
	default:
		return out, invalid(file, "Expected an .aab or .apk file.")
	}
	path := resolve(root, file)
	size, err := sizeOf(path, limit)
	if err != nil {
		return out, err
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	if err = inspectArchive(f, size, &out); err != nil {
		var failureInfo *cliError
		if errors.As(err, &failureInfo) {
			return out, err
		}
		return out, failure(exitInput, "INVALID_ARTIFACT", "Cannot read the compiled Android manifest or ZIP directory.", "Provide the original .aab or .apk build.").with("file", file)
	}
	if pkg != "" && out.Package != pkg {
		return out, failure(exitInput, "PACKAGE_MISMATCH", "Build application ID differs from the target.", "Check the variant and manifest.").with("file", file).with("actual", out.Package).with("expected", pkg)
	}
	if mode == releaseBuild {
		if out.Marker == nil {
			return out, failure(exitInput, "INVALID_INPUT", "Missing signing metadata. Supply a signed release build.", "Sign in your Android build environment before publishing.").with("path", file)
		}
		if out.Debug {
			return out, invalid(file, "Debuggable builds cannot be published to a track.")
		}
	}
	out.FileInfo, err = fingerprint(root, file, limit, out.MIME)
	if err != nil {
		return out, err
	}
	old, e1 := f.Stat()
	current, e2 := os.Stat(path)
	if e1 != nil || e2 != nil || !os.SameFile(old, current) || out.Size != size {
		return out, invalid(file, "Build changed during inspection.")
	}
	return out, nil
}

func verifySymbols(root, file string) error {
	if !strings.EqualFold(filepath.Ext(file), ".zip") {
		return invalid(file, "Native symbols must be supplied as a ZIP file.")
	}
	z, err := zip.OpenReader(resolve(root, file))
	if err != nil {
		return failure(exitInput, "INVALID_SYMBOLS", "Unable to read native symbols ZIP.", "").with("file", file)
	}
	defer z.Close()
	found := false
	for _, e := range z.File {
		if e.Flags&1 != 0 || e.Name == "AndroidManifest.xml" || e.Name == "BundleConfig.pb" || e.Name == "classes.dex" {
			return invalid(file, "Expected an unencrypted archive of native symbols.")
		}
		switch strings.ToLower(filepath.Ext(e.Name)) {
		case ".so", ".sym", ".dbg", ".debug":
			found = found || e.UncompressedSize64 > 0
		}
	}
	if !found {
		return invalid(file, "No native debug symbols found in ZIP.")
	}
	return nil
}

var mappingLine = regexp.MustCompile(`(?m)^(?:# (?:compiler: (?:R8|D8)|pg_map_id:)|\S+ -> \S+:\s*$)`)

func debugFile(root, file string, native bool) (*FileInfo, error) {
	if file == "" {
		return nil, nil
	}
	info, err := fingerprint(root, file, 2000*mib, octets)
	if err != nil {
		return nil, err
	}
	if native {
		err = verifySymbols(root, file)
	} else {
		f, openErr := os.Open(resolve(root, file))
		if openErr != nil {
			return nil, openErr
		}
		defer f.Close()
		header, readErr := io.ReadAll(io.LimitReader(f, 256*1024))
		if readErr != nil {
			return nil, readErr
		}
		if bytes.IndexByte(header, 0) >= 0 || !mappingLine.Match(header) {
			return nil, invalid(file, "Expected a ProGuard or R8 mapping file for this version.")
		}
	}
	return &info, err
}
