package cli

import (
	"fmt"
	"regexp"
	"strings"
)

func str(m object, k string) string {
	value, _ := m[k].(string)
	return value
}

func records(m object, k string) ([]object, error) {
	raw, exists := m[k]
	if !exists {
		return []object{}, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, unexpected("Expected a list in the API response.").with("field", k)
	}
	rows := make([]object, 0, len(items))
	for _, item := range items {
		row, ok := item.(object)
		if !ok {
			return nil, unexpected("Invalid entry in the API response.").with("field", k)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func stringList(m object, k string) ([]string, error) {
	raw, exists := m[k]
	if !exists {
		return []string{}, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, unexpected("Expected a list of strings in the API response.").with("field", k)
	}
	result := make([]string, len(items))
	for i, item := range items {
		val, ok := item.(string)
		if !ok || val == "" {
			return nil, unexpected("Expected nonempty strings in the API response.").with("field", k)
		}
		result[i] = val
	}
	return result, nil
}

func reasonOf(info object) string {
	for _, key := range []string{"details", "errors"} {
		entries, _ := records(info, key)
		for _, row := range entries {
			if reason := str(row, "reason"); reason != "" {
				return reason
			}
		}
	}
	return str(info, "status")
}

var expiredEdit = regexp.MustCompile(`(?i)edit.*(expired|invalidated|deleted)`)

func apiError(status int, output object, operation string, cloud bool, token string) *cliError {
	info, _ := output["error"].(object)
	reason := reasonOf(info)
	message := redact(valueOr(str(info, "message"), fmt.Sprintf("Google API request failed (HTTP %d).", status)), token)
	var e *cliError
	switch {
	case status == 401 || status == 403:
		hint := "Check token scope, API enablement and Play Console permissions."
		if cloud {
			hint = "Check the Cloud project, cloud-platform scope and IAM permissions."
		}
		e = failure(exitAuth, "ACCESS_DENIED", message, hint)
	case reason == "CHANGES_ALREADY_IN_REVIEW":
		e = conflict("IN_REVIEW", message, "Wait for the pending review to complete.")
	case status == 409 && (cloud || !strings.Contains(operation, "/edits")):
		e = conflict("RESOURCE_CONFLICT", message, "Review the target identity and existing resources before retrying.")
	case status == 409 || expiredEdit.MatchString(message):
		e = conflict("EDIT_CONFLICT", message, "Stop other publishers, check Play Console and run diff again.")
	case status == 404:
		hint := "Check the package name, initial Console upload, track name and edit lifetime."
		if cloud {
			hint = "Check the Cloud project and service account ID."
		}
		e = failure(exitAPI, "NOT_FOUND", message, hint)
	case status == 408 || status == 429 || status >= 500:
		e = failure(exitTransient, "SERVICE_UNAVAILABLE", message, "Retry later with backoff.")
	case cloud:
		e = failure(exitAPI, "CLOUD_REJECTED", message, "Review the Cloud service and the indicated request.")
	default:
		e = failure(exitAPI, "PLAY_REJECTED", message, "Review Play Console requirements and the indicated request.")
	}
	if reason != "" {
		e.with("reason", redact(reason, token))
	}
	return e.with("operation", operation).with("httpStatus", status)
}

// Never repeat a write when the connection failed after a request might have
// reached Google. A rejected request (e.g. HTTP 429) is a different outcome.
func uncertain(err error, action string) *cliError {
	e := asFailure(err)
	if (e.exit == exitTransient || e.Code == "INVALID_RESPONSE" || e.Code == "INTERRUPTED") && e.Details["httpStatus"] != 429 {
		return failure(exitUnknown, "OUTCOME_UNKNOWN", "Google may have accepted "+action+". No automatic retry was attempted.", "Check status and the relevant console before trying again.").with("action", action).with("cause", e.Code)
	}
	return e
}
