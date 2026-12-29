package cli

import (
	"encoding/csv"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var responseHeader = regexp.MustCompile(`(?i)^response(?: id)?\b`)

func csvSummary(input string) (object, error) {
	r := csv.NewReader(strings.NewReader(input))
	badCSV := failure(exitInput, "INVALID_CSV", "Could not parse the Data safety CSV.", "Export a fresh template from Play Console.")
	header, err := r.Read()
	if err != nil || r.InputOffset() > 65536 {
		return nil, badCSV
	}
	if len(header) < 4 || !strings.HasPrefix(strings.ToLower(header[0]), "question id") || !responseHeader.MatchString(header[1]) || !strings.EqualFold(header[2], "response value") || !strings.EqualFold(header[3], "answer requirement") {
		return nil, invalid("csv", "Expected a Google Play Data safety CSV header.")
	}
	ids := map[[2]string]bool{}
	selected := map[string]bool{}
	rows, answered := 0, 0
	for {
		previous := r.InputOffset()
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || r.InputOffset()-previous > 65536 {
			return nil, badCSV
		}
		rows++
		field := "row " + strconv.Itoa(rows+1)
		id, answer, value, requirement := row[0], row[1], row[2], row[3]
		pair := [2]string{id, answer}
		if strings.TrimSpace(id) == "" || ids[pair] {
			return nil, invalid(field, "Missing or duplicate question/response ID.")
		}
		ids[pair] = true
		if value != "TRUE" && value != "FALSE" && value != "" {
			return nil, invalid(field, "Response value must be TRUE, FALSE or empty.")
		}
		if value == "" && requirement == "REQUIRED" {
			return nil, invalid(field, "Missing required response.")
		}
		if requirement == "SINGLE_CHOICE" && value == "TRUE" {
			if selected[id] {
				return nil, invalid(field, "Duplicate answer for a single-choice question.")
			}
			selected[id] = true
		}
		if value != "" {
			answered++
		}
	}
	if answered == 0 {
		return nil, invalid("csv", "The Data safety CSV has no answers.")
	}
	return object{"rows": rows, "answered": answered, "sha256": hashBytes([]byte(input))}, nil
}

func (a *App) dataSafety(c *client, o args) (object, error) {
	pkg := o.flags["package"]
	text, err := a.text(o.flags["csv"], 5*mib)
	if err != nil {
		return nil, err
	}
	result, err := csvSummary(text)
	if err != nil {
		return nil, err
	}
	result["operation"], result["packageName"] = "dataSafety", pkg
	id, err := digest(result)
	if err != nil {
		return nil, err
	}
	delete(result, "operation")
	result["planId"] = id
	if err = pin(id, o.flags["expect"], "planId"); err != nil {
		return nil, err
	}
	if o.has("dry-run") {
		result["state"] = "previewed"
		result["warnings"] = []string{"Submitting directly overwrites the Data safety declaration outside an edit. Only CSV structure was checked. Verify each answer against the app and its SDKs."}
		result["requires"] = []string{"--confirm " + pkg, "--expect " + id}
		return result, nil
	}
	if err = confirm(pkg, o.flags["confirm"]); err != nil {
		return nil, err
	}
	if !o.has("expect") {
		return nil, invalid("expect", "Provide --expect with the reviewed data-safety --dry-run planId.")
	}
	if _, err = c.call("POST", appPath(pkg)+"/dataSafety", object{"safetyLabels": text}); err != nil {
		return nil, uncertain(err, "Data safety submission")
	}
	result["state"] = "submitted"
	return result, nil
}

func (c *client) share(o args) (object, error) {
	build, err := inspectArtifact(".", o.flags["artifact"], o.flags["package"], internalSharing)
	if err != nil {
		return nil, err
	}
	id, err := digest(object{"operation": "share", "artifact": build})
	if err != nil {
		return nil, err
	}
	if err = pin(id, o.flags["expect"], "planId"); err != nil {
		return nil, err
	}
	result := object{"packageName": build.Package, "artifact": build, "planId": id, "state": "previewed"}
	if o.has("dry-run") {
		result["requires"] = []string{"--confirm " + build.Package}
		return result, nil
	}
	if err = confirm(build.Package, o.flags["confirm"]); err != nil {
		return nil, err
	}
	kind := "bundle"
	if build.Kind == "apk" {
		kind = "apk"
	}
	path := api + "/internalappsharing/" + segment(build.Package) + "/artifacts/" + kind
	data, err := c.uploadFile(path, ".", build.FileInfo)
	if err != nil {
		return nil, uncertain(err, "internal app sharing upload")
	}
	download := str(data, "downloadUrl")
	u, err := url.Parse(download)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != "play.google.com" || str(data, "sha256") != "" && hashHex(str(data, "sha256")) != build.SHA {
		return nil, failure(exitUnknown, "OUTCOME_UNKNOWN", "Internal sharing returned incomplete or inconsistent metadata.", "Check Play Console before retrying. Do not distribute an unverified link.")
	}
	result["state"], result["downloadUrl"] = "shared", download
	if fingerprint := str(data, "certificateFingerprint"); fingerprint != "" {
		result["certificateFingerprint"] = fingerprint
	}
	return result, nil
}
