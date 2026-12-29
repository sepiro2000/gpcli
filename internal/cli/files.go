package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	mib    int64 = 1 << 20
	octets       = "application/octet-stream"
)

type FileInfo struct {
	File string `json:"file"`
	Size int64  `json:"size"`
	SHA  string `json:"sha256"`
	MIME string `json:"mime"`
}

func sorted[T any](m map[string]T) []string { return slices.Sorted(maps.Keys(m)) }
func valueOr(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

func resolve(root, file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	return filepath.Join(root, file)
}

func rootDir(path string) string {
	if path == "-" {
		return "."
	}
	return filepath.Dir(path)
}

func relative(root, path string) string {
	base, e1 := filepath.Abs(root)
	full, e2 := filepath.Abs(path)
	if e1 == nil && e2 == nil {
		if p, err := filepath.Rel(base, full); err == nil {
			return filepath.ToSlash(p)
		}
	}
	return filepath.ToSlash(path)
}

func sizeOf(path string, limit int64) (int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return 0, invalid(path, "Expected a non-empty regular file within the size limit.").with("maxBytes", limit)
	}
	return st.Size(), nil
}

func readFile(path string, limit int64) ([]byte, error) {
	size, err := sizeOf(path, limit)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, invalid(path, "File size changed during read.")
	}
	return data, nil
}

func decodeText(data []byte, path string) (string, error) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", failure(exitInput, "ENCODING", "Expected UTF-8 text without NUL characters.", "").with("path", path)
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

func (a *App) text(path string, limit int64) (string, error) {
	var data []byte
	var err error
	if path == "-" {
		if a.InputTerminal || a.In == nil {
			return "", invalid(path, "Provide data on standard input.")
		}
		data, err = io.ReadAll(io.LimitReader(a.In, limit+1))
		if int64(len(data)) > limit {
			return "", invalid(path, "Standard input is too large.")
		}
	} else {
		data, err = readFile(path, limit)
	}
	if err != nil {
		return "", err
	}
	return decodeText(data, path)
}

// Reject duplicate JSON keys rather than silently accepting the last value,
// especially for package, track, fraction and credentials-related options.
func checkValue(d *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	token, err := d.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			name, ok := k.(string)
			if e != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
			if !checkValue(d, depth+1) {
				return false
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if !checkValue(d, depth+1) {
				return false
			}
		}
		_, err = d.Token()
	case json.Delim('}'), json.Delim(']'):
		return false
	case nil:
		return true
	}
	return err == nil
}

func (a *App) readJSON(path string) (any, error) {
	raw, err := a.text(path, 2*mib)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	var value any
	if !checkValue(decoder, 0) || json.Unmarshal([]byte(raw), &value) != nil {
		return nil, failure(exitInput, "INVALID_JSON", "Expected one valid JSON document with unique keys.", "").with("path", path)
	}
	return value, nil
}

func checkNewFile(path string) error {
	_, err := os.Lstat(path)
	if err == nil {
		return fileExists(path)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	st, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return invalid(path, "Expected an output directory.")
	}
	return nil
}

func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(path)
		return errors.Join(err, closeErr)
	}
	return nil
}

func encode(v any, pretty bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	err := enc.Encode(v)
	return buf.Bytes(), err
}

func newJSON(path string, v any) error {
	data, err := encode(v, true)
	if err != nil {
		return err
	}
	return writeNew(path, data)
}

func hashBytes(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func fingerprint(root, file string, maxBytes int64, mime string) (FileInfo, error) {
	path := resolve(root, file)
	size, err := sizeOf(path, maxBytes)
	if err != nil {
		return FileInfo{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return FileInfo{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, size+1))
	if err != nil {
		return FileInfo{}, err
	}
	if n != size {
		return FileInfo{}, invalid(path, "File size changed during read.")
	}
	return FileInfo{file, size, hex.EncodeToString(h.Sum(nil)), mime}, nil
}

// Marshal through ordinary JSON values to sort keys at every level, including
// typed Go structs. Keep the same plan/diff hash format as the original CLI.
func normalized(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var value any
	if err = json.Unmarshal(b, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func digest(v any) (string, error) {
	normalized, err := normalized(v)
	if err != nil {
		return "", err
	}
	data, err := encode(normalized, false)
	if err != nil {
		return "", err
	}
	return hashBytes(bytes.TrimSuffix(data, []byte("\n"))), nil
}

func fields(v any) (object, error) {
	n, err := normalized(v)
	if err != nil {
		return nil, err
	}
	obj, ok := n.(object)
	if !ok {
		return nil, errors.New("object required")
	}
	return obj, nil
}

func convert(src, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}
