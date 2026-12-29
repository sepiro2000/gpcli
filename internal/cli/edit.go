package cli

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func segment(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func validResource(value string) bool {
	return singleLine(value) && value != "." && value != ".." && !strings.ContainsAny(value, "/\\")
}

func appPath(pkg string) string { return api + "/" + segment(pkg) }

func lockPackage(pkg string) (func() error, error) {
	owner := "user"
	if uid := os.Getuid(); uid >= 0 {
		owner = strconv.Itoa(uid)
	}
	path := filepath.Join(os.TempDir(), "gpcli-"+owner+"-"+hashBytes([]byte(pkg))[:24]+".lock")
	err := writeNew(path, []byte(strconv.Itoa(os.Getpid())))
	if errors.Is(err, fs.ErrExist) {
		return nil, conflict("EDIT_BUSY", "Another local edit may be active.", "Check the PID before removing a stale lock. Serialize all publishers for this app.").with("path", path)
	}
	if err != nil {
		return nil, err
	}
	return func() error { return os.Remove(path) }, nil
}

type edit struct {
	client          *client
	id, path, state string
}

func (e *edit) get(resource string) (object, error) { return e.client.get(e.path + "/" + resource) }
func (e *edit) list(resource, key string) ([]object, error) {
	obj, err := e.get(resource)
	if err != nil {
		return nil, err
	}
	return records(obj, key)
}

func (e *edit) write(method, resource string, body any) error {
	_, err := e.client.call(method, e.path+"/"+resource, body)
	return err
}

func (e *edit) validate() error {
	res, err := e.client.call("POST", e.path+":validate", nil)
	if err != nil {
		return err
	}
	if str(res, "id") != e.id {
		return unexpected("Google did not confirm validation for this edit.")
	}
	return nil
}

func (e *edit) commit(review string) error {
	path := e.path + ":commit?changesInReviewBehavior=ERROR_IF_IN_REVIEW"
	if review == "defer" {
		path += "&changesNotSentForReview=true"
	}
	if e.client.ctx.Err() != nil {
		return interrupted()
	}
	res, err := e.client.call("POST", path, nil)
	if err == nil && str(res, "id") != e.id {
		err = unexpected("Missing or unexpected commit ID.")
	}
	if err != nil {
		issue := uncertain(err, "edits.commit")
		if issue.exit == exitUnknown {
			e.state = "unknown"
		}
		return issue
	}
	e.state = "committed"
	return nil
}

func (e *edit) discard() error {
	c := *e.client
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), 15*time.Second)
	defer cancel()
	c.ctx = ctx
	_, err := c.call("DELETE", e.path, nil)
	if err != nil && asFailure(err).Code != "NOT_FOUND" {
		return err
	}
	e.state = "discarded"
	return nil
}

// Even a read-only listing inspection opens an edit, which can invalidate a
// concurrent edit by the same principal. Release the local lock last.
func (c *client) withEdit(pkg string, run func(*edit) (object, error)) (result object, err error) {
	unlock, err := lockPackage(pkg)
	if err != nil {
		return nil, err
	}
	e := &edit{client: c}
	defer func() {
		if e.state == "open" {
			if cleanup := e.discard(); cleanup != nil {
				cause := asFailure(cleanup).Code
				if err != nil {
					err = asFailure(err).with("cleanup", cause)
				} else {
					err = failure(exitAPI, "CLEANUP_FAILED", "Could not discard the temporary edit.", "No commit was requested. Check permissions or wait for edit expiration.").with("cause", cause)
				}
			}
		}
		if release := unlock(); release != nil {
			if err == nil {
				err = conflict("LOCK_CLEANUP", "Local lock cleanup failed.", "Check the edit state and lock before retrying.")
			} else {
				err = asFailure(err).with("lockCleanup", "failed")
			}
		}
		if err != nil && e.id != "" {
			err = asFailure(err).with("editId", e.id).with("editState", e.state)
		}
	}()
	path := appPath(pkg) + "/edits"
	opened, err := c.call("POST", path, object{})
	if err != nil {
		return nil, err
	}
	id := str(opened, "id")
	if !validResource(id) {
		return nil, unexpected("Google did not return a valid edit ID.")
	}
	e.id, e.path, e.state = id, path+"/"+segment(id), "open"
	return run(e)
}
