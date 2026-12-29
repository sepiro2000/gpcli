package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Optionally replay mock requests against a local snapshot of Google's Play
// Discovery document. Neither the test suite nor the CLI fetches it.
func discoveryCheck(t *testing.T) func(call) {
	file := os.Getenv("GPCLI_TEST_DISCOVERY")
	if file == "" {
		return nil
	}
	var spec object
	if err := json.Unmarshal(readBytes(t, file), &spec); err != nil {
		t.Fatal(err)
	}
	match(t, spec["name"], "androidpublisher")
	match(t, spec["version"], "v3")
	var methods []object
	var collect func(object)
	collect = func(node object) {
		for _, method := range nested(node, "methods") {
			methods = append(methods, method.(object))
		}
		for _, res := range nested(node, "resources") {
			collect(res.(object))
		}
	}
	collect(spec)
	var verify func(any, object, string)
	verify = func(value any, schema object, key string) {
		t.Helper()
		if ref := str(schema, "$ref"); ref != "" {
			schema = nested(nested(spec, "schemas"), ref)
		}
		if schema == nil || schema["readOnly"] == true {
			t.Fatalf("%s is unknown or read-only", key)
		}
		if enum := items(schema, "enum"); len(enum) > 0 && !slices.Contains(enum, value) {
			t.Fatalf("%s not in supported values %v", key, enum)
		}
		valid := false
		switch schema["type"] {
		case "string":
			_, valid = value.(string)
		case "boolean":
			_, valid = value.(bool)
			valid = valid || value == "true" || value == "false"
		case "number":
			_, valid = value.(float64)
		case "integer":
			_, err := strconv.ParseInt(fmt.Sprint(value), 10, 64)
			valid = err == nil
		case "object":
			data, ok := value.(object)
			valid = ok
			for k, v := range data {
				verify(v, nested(nested(schema, "properties"), k), key+"."+k)
			}
		case "array":
			values, ok := value.([]any)
			valid = ok
			for _, v := range values {
				verify(v, nested(schema, "items"), key+"[]")
			}
		}
		if !valid {
			t.Fatalf("wrong type for %s, expected %v", key, schema["type"])
		}
	}
	return func(c call) {
		t.Helper()
		path := strings.TrimPrefix(c.path, "/upload/")
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		for _, method := range methods {
			if method["httpMethod"] != c.method {
				continue
			}
			route := strings.Split(valueOr(str(method, "flatPath"), str(method, "path")), "/")
			if len(parts) != len(route) {
				continue
			}
			matches := true
			for i, part := range route {
				_, suffix, variable := strings.Cut(part, "}")
				if (!variable && part != parts[i]) || (variable && (!strings.HasSuffix(parts[i], suffix) || len(parts[i]) <= len(suffix))) {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			id := str(method, "id")
			params := nested(method, "parameters")
			for i, part := range route {
				variable, suffix, _ := strings.Cut(part, "}")
				key := strings.TrimPrefix(variable, "{")
				if param := nested(params, key); param != nil && param["location"] == "path" {
					verify(strings.TrimSuffix(parts[i], suffix), param, id+"."+key)
				}
			}
			for key, values := range c.query {
				param := nested(params, key)
				if param == nil {
					param = nested(nested(spec, "parameters"), key)
				}
				if param["location"] != "query" {
					t.Fatalf("%s has no query parameter %s", id, key)
				}
				for _, v := range values {
					verify(v, param, id+"."+key)
				}
			}
			if strings.HasPrefix(c.path, "/upload/") {
				upload := nested(method, "mediaUpload")
				mime := c.headers.Get("Content-Type")
				n := int64(len(c.data))
				if c.query.Get("uploadType") == "resumable" {
					mime = c.headers.Get("X-Upload-Content-Type")
					n, _ = strconv.ParseInt(c.headers.Get("X-Upload-Content-Length"), 10, 64)
				}
				limit, _ := strconv.ParseInt(str(upload, "maxSize"), 10, 64)
				accepted, _ := stringList(upload, "accept")
				group, _, _ := strings.Cut(mime, "/")
				if n < 1 || n > limit || method["supportsMediaUpload"] != true || (!slices.Contains(accepted, mime) && !slices.Contains(accepted, group+"/*")) {
					t.Fatalf("unsupported upload %s %s %d", id, mime, n)
				}
			} else if schema := nested(method, "request"); schema != nil {
				verify(c.body, schema, id)
			} else if len(c.data) > 0 {
				t.Fatalf("%s should have no body", id)
			}
			return
		}
		t.Fatalf("no Play API method for %s", c.key)
	}
}
