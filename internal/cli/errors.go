package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"unicode"
)

const (
	exitInternal    = 1
	exitInput       = 2
	exitAuth        = 3
	exitConflict    = 4
	exitAPI         = 5
	exitTransient   = 6
	exitUnknown     = 7
	exitInterrupted = 130
)

type object = map[string]any

type cliError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
	Details   object `json:"details,omitempty"`
	Retryable bool   `json:"retryable"`
	exit      int
}

func (e *cliError) Error() string { return e.Code + ": " + e.Message }
func failure(status int, code, msg, hint string) *cliError {
	return &cliError{Code: code, Message: msg, Hint: hint, exit: status, Retryable: status == exitTransient}
}

func (e *cliError) with(key string, value any) *cliError {
	if e.Details == nil {
		e.Details = object{}
	}
	e.Details[key] = value
	return e
}

func invalid(path, msg string) *cliError {
	e := failure(exitInput, "INVALID_INPUT", msg, "")
	if path != "" {
		e.with("path", path)
	}
	return e
}

func conflict(code, msg, hint string) *cliError { return failure(exitConflict, code, msg, hint) }
func unexpected(msg string) *cliError           { return failure(exitAPI, "INVALID_RESPONSE", msg, "") }
func interrupted() *cliError {
	return failure(exitInterrupted, "INTERRUPTED", "Command interrupted.", "")
}

func fileExists(path string) *cliError {
	return conflict("FILE_EXISTS", "Output already exists.", "Choose a new output path.").with("path", path)
}

func asFailure(err error) *cliError {
	var known *cliError
	if errors.As(err, &known) {
		return known
	}
	if errors.Is(err, context.Canceled) {
		return interrupted()
	}
	var p *fs.PathError
	if errors.As(err, &p) {
		if errors.Is(p, fs.ErrExist) {
			return fileExists(p.Path)
		}
		reason := "IO_ERROR"
		switch {
		case errors.Is(p, fs.ErrNotExist):
			reason = "ENOENT"
		case errors.Is(p, fs.ErrPermission):
			reason = "EACCES"
		}
		return failure(exitInput, "FILE_ERROR", "Could not access a local file.", "Check the path, file permissions and available space.").with("path", p.Path).with("reason", reason)
	}
	// Raw auth and HTTP errors can include credentials or a private upload URI.
	return failure(exitInternal, "INTERNAL", "Unexpected local failure.", "Check gpcli version and the manifest.")
}

func pin(actual, expected, field string) error {
	if expected != "" && expected != actual {
		return conflict("PLAN_CHANGED", "The plan has changed since preview.", "Review the latest plan or diff.").with(field, actual)
	}
	return nil
}

func confirm(pkg, confirmed string) error {
	if pkg != confirmed || pkg == "" {
		return conflict("CONFIRM_PACKAGE", "Explicit package confirmation is required.", "Review the preview and pass --confirm "+pkg+".")
	}
	return nil
}

func verifyHash(actual, expected, file string) error {
	if !strings.EqualFold(actual, expected) {
		return conflict("HASH_MISMATCH", "File content does not match the plan.", "Re-run plan and check the input file.").with("file", file)
	}
	return nil
}

var (
	pemBlock    = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)
	secretParam = regexp.MustCompile(`(?i)(Bearer\s+|(?:upload_id|access_token|refresh_token|client_secret|assertion)=)[^\s&"']+`)
	accessToken = regexp.MustCompile(`\bya29\.[a-zA-Z0-9_.-]+`)
)

func redact(s string, tokens ...string) string {
	for _, token := range append(tokens, os.Getenv("GPCLI_ACCESS_TOKEN"), os.Getenv("GPCLI_CLOUD_ACCESS_TOKEN")) {
		if token != "" {
			s = strings.ReplaceAll(s, token, "[redacted]")
		}
	}
	s = pemBlock.ReplaceAllString(s, "[redacted]")
	s = secretParam.ReplaceAllString(s, "$1[redacted]")
	s = accessToken.ReplaceAllString(s, "[redacted]")
	r := []rune(strings.Map(func(v rune) rune {
		if unicode.IsControl(v) {
			return ' '
		}
		return v
	}, s))
	if len(r) > 1500 {
		r = r[:1500]
	}
	return string(r)
}
