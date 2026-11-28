package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"ixpm/internal/support"
)

// JSON writes a JSON response (pretty printed like Laravel's
// JSON_PRETTY_PRINT on the public endpoints).
func JSON(w http.ResponseWriter, status int, v any, pretty bool) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "    ")
	}
	_ = enc.Encode(v)
}

// jsonError mirrors Laravel's abort() JSON shape {"message": "..."}.
func jsonError(w http.ResponseWriter, status int, msg string) {
	JSON(w, status, map[string]string{"message": msg}, false)
}

// JSONError is the exported form for handlers.
func JSONError(w http.ResponseWriter, status int, msg string) { jsonError(w, status, msg) }

// TextError writes a plain text error (API middleware convention).
func TextError(w http.ResponseWriter, status int, msg string) { textError(w, status, msg) }

// JSONNotFound renders Laravel's 404 model-binding message for JSON
// clients and a plain 404 otherwise.
func JSONNotFound(w http.ResponseWriter, r *http.Request) {
	if support.ExpectsJSON(r) {
		jsonError(w, http.StatusNotFound, "No query results for model")
		return
	}
	http.NotFound(w, r)
}

// JSONAbort mirrors abort(code, message) with content negotiation.
func JSONAbort(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if support.ExpectsJSON(r) {
		jsonError(w, status, msg)
		return
	}
	http.Error(w, msg, status)
}

// ValidationError renders Laravel's 422 shape.
func ValidationError(w http.ResponseWriter, errors map[string][]string) {
	msg := "The given data was invalid."
	if len(errors) == 0 {
		msg = "The given data was invalid."
	}
	JSON(w, http.StatusUnprocessableEntity, map[string]any{"message": msg, "errors": errors}, false)
}

// Text writes a text/plain response.
func Text(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// HTML writes an HTML response.
func HTML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// Redirect flashes the alerts and redirects.
func Redirect(w http.ResponseWriter, r *http.Request, url string, status int) {
	http.Redirect(w, r, url, status)
}

// Structured renders a value as YAML (text/plain) or JSON per the
// provisioner/sflow controllers' convention. Unknown formats yield an
// empty 200 response.
func Structured(w http.ResponseWriter, format string, v any) {
	switch strings.ToLower(format) {
	case "yaml":
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(v); err != nil {
			textError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = enc.Close()
		Text(w, http.StatusOK, buf.String())
	case "json":
		b, err := json.MarshalIndent(v, "", "    ")
		if err != nil {
			textError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(append(b, '\n'))
	default:
		Text(w, http.StatusOK, "")
	}
}

// Atoi parses an int path/query value returning 0 on failure.
func Atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// Atoi64 parses an int64 path/query value returning 0 on failure.
func Atoi64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// IsInt reports whether s is a strict integer (PHP is_numeric for ints).
func IsInt(s string) bool {
	_, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil
}

// QueryList returns a query parameter as a list (repeated keys or comma
// separated).
func QueryList(r *http.Request, key string) []string {
	vals := r.URL.Query()[key]
	if len(vals) == 1 && strings.Contains(vals[0], ",") {
		return strings.Split(vals[0], ",")
	}
	return vals
}

// QueryInts returns a query parameter as ints (non-ints dropped).
func QueryInts(r *http.Request, key string) []int64 {
	var out []int64
	for _, v := range QueryList(r, key) {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// Truthy mirrors PHP boolean coercion for form values.
func Truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "0", "false", "off", "no", "null":
		return false
	}
	return true
}

// BoolParam reads a boolean from query or form.
func BoolParam(r *http.Request, key string) bool {
	return Truthy(r.URL.Query().Get(key))
}
