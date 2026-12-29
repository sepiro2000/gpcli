package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const chunkSize = 8 * mib

func (c *client) uploadBytes(path, mime string, data []byte, query url.Values) (object, error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("uploadType", "media")
	result, err := c.request(request{
		method: "POST", target: "/upload" + path + "?" + query.Encode(), body: data,
		headers: http.Header{"Content-Type": {mime}},
	})
	return result.data, err
}

func (c *client) uploadFile(path, root string, file FileInfo) (object, error) {
	local := resolve(root, file.File)
	if file.Size <= chunkSize {
		data, err := readFile(local, chunkSize)
		if err != nil {
			return nil, err
		}
		if err = verifyHash(hashBytes(data), file.SHA, file.File); err != nil {
			return nil, err
		}
		return c.uploadBytes(path, file.MIME, data, nil)
	}
	f, err := os.Open(local)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() != file.Size {
		return nil, invalid(file.File, "File size changed after planning.")
	}
	init, err := c.request(request{
		method: "POST", target: "/upload" + path + "?uploadType=resumable",
		headers: http.Header{
			"X-Upload-Content-Type":   {file.MIME},
			"X-Upload-Content-Length": {strconv.FormatInt(file.Size, 10)},
		},
	})
	if err != nil {
		return nil, err
	}
	session := init.headers.Get("Location")
	u, err := url.Parse(session)
	if err != nil || !u.IsAbs() {
		return nil, unexpected("Missing resumable upload session.")
	}
	if _, err = c.destination(session); err != nil {
		return nil, err
	}
	return c.resume(session, file, f)
}

var rangeHeader = regexp.MustCompile(`(?i)^(?:bytes=)?0-([0-9]+)$`)

func nextPosition(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	match := rangeHeader.FindStringSubmatch(strings.TrimSpace(value))
	if len(match) > 0 {
		n, err := strconv.ParseInt(match[1], 10, 62)
		if err == nil {
			return n + 1, nil
		}
	}
	return 0, unexpected("Unexpected resumable upload Range.")
}

// Keep unacknowledged bytes in the buffer. A partial acknowledgement moves
// the window, so every byte is read and hashed exactly once. The final chunk
// is sent only after verifying the digest of the entire stream.
func (c *client) resume(session string, file FileInfo, reader io.Reader) (object, error) {
	h := sha256.New()
	buffer := make([]byte, chunkSize)
	var offset, kept int64
	failures := 0
	for offset < file.Size {
		end := min(offset+chunkSize, file.Size)
		data := buffer[:end-offset]
		if _, err := io.ReadFull(reader, data[kept:]); err != nil {
			return nil, invalid(file.File, "Short read during upload. Check the build file.")
		}
		h.Write(data[kept:])
		if end == file.Size {
			if err := verifyHash(hex.EncodeToString(h.Sum(nil)), file.SHA, file.File); err != nil {
				return nil, err
			}
		}
		r := request{method: "PUT", target: session, operation: "upload chunk", resumable: true, body: data,
			headers: http.Header{"Content-Type": {file.MIME}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", offset, end-1, file.Size)}},
		}
		var res response
		for {
			var err error
			res, err = c.request(r)
			if err == nil {
				break
			}
			if asFailure(err).exit != exitTransient || failures >= 4 {
				return nil, err
			}
			if err = c.backoff(failures); err != nil {
				return nil, err
			}
			failures++
			// The failure could have occurred after Google persisted bytes.
			// Query the session before attempting to send any data again.
			r.operation = "query upload offset"
			r.headers.Set("Content-Range", fmt.Sprintf("bytes */%d", file.Size))
			r.body = nil
		}
		if res.status != 308 {
			if end != file.Size {
				return nil, unexpected("Upload ended before all bytes were sent.")
			}
			return res.data, nil
		}
		next, err := nextPosition(res.headers.Get("Range"))
		if err != nil {
			return nil, err
		}
		if next < offset || next > end || next == file.Size {
			return nil, unexpected("Invalid server upload offset.")
		}
		if next == offset {
			if failures >= 4 {
				return nil, failure(exitTransient, "UPLOAD_STALLED", "Server did not advance the upload offset.", "")
			}
			if err = c.backoff(failures); err != nil {
				return nil, err
			}
			failures++
		} else {
			failures = 0
		}
		kept = int64(copy(buffer, data[next-offset:]))
		offset = next
	}
	return nil, unexpected("Missing upload result.")
}
