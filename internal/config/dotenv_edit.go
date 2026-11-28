package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Line-level .env editing mirroring IXP\Utils\DotEnv\DotEnvParser /
// DotEnvWriter: the file is parsed into lines (raw comment / blank lines, and
// KEY=value entries with an optional trailing comment) so that the Settings
// screen can update, add or remove individual variables while preserving the
// rest of the file byte-for-byte.

// DotEnvLine is one line of a .env file.
type DotEnvLine struct {
	Raw     string // verbatim line (comment or blank lines only)
	Key     string
	Value   string // value without quotes / inline comment
	Quoted  bool   // the original value was quoted
	Comment string // trailing "# ..." comment (without the '#')
}

// IsEntry reports whether the line is a KEY=value entry.
func (l DotEnvLine) IsEntry() bool { return l.Key != "" }

// DotEnv is a parsed .env file.
type DotEnv struct {
	Lines []DotEnvLine
}

var (
	reEnvBadKey   = regexp.MustCompile(`^(?:\s*=)|([\w_]+\s+=)|([\w_]+=\s+[\w_"']+).*`)
	reEnvNested   = regexp.MustCompile(`^\s*[\w_]+=\s*[^#]*\$(?:\{[^}]+\}|[\w_]+)`)
	reEnvKey      = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)
	reEnvInt      = regexp.MustCompile(`^-?[0-9]+$`)
	reEnvPlain    = regexp.MustCompile(`^\s*[\w/.\_\-,:=+]+\s*$`)
	reEnvNeedsQte = regexp.MustCompile(`[^\w/.\_\-,:=+]`)
)

// ParseDotEnv splits content into lines, rejecting the constructs the PHP
// parser rejects (so the user gets the same "incompatible .env" message).
func ParseDotEnv(content string) (*DotEnv, error) {
	lines := regexp.MustCompile(`\r\n|\r|\n`).Split(content, -1)
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	d := &DotEnv{}
	seen := map[string]bool{}
	for _, raw := range lines {
		line := raw
		if len(line) > 0 && !strings.HasPrefix(line, "#") {
			m := reEnvBadKey.FindStringSubmatch(line)
			if m != nil && m[0] != "" {
				return nil, fmt.Errorf("Cannot parse .env line: %s", line)
			}
			if reEnvNested.MatchString(line) {
				return nil, fmt.Errorf("Cannot parse .env line as nested variables are not supported: %s", line)
			}
			idx := strings.Index(line, "=")
			if idx > 1 {
				key := strings.TrimSpace(line[:idx])
				if !reEnvKey.MatchString(key) {
					return nil, fmt.Errorf("Invalid key name: %s", line[:idx])
				}
				valuePart, comment := splitEnvValueAndComment(line[idx+1:])
				value := strings.TrimSpace(valuePart)
				quoted := false
				if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
					value, quoted = value[1:len(value)-1], true
				}
				if seen[key] {
					return nil, fmt.Errorf("Cannot parse .env - at least two variables have the same name: %s", key)
				}
				seen[key] = true
				d.Lines = append(d.Lines, DotEnvLine{Key: key, Value: value, Quoted: quoted, Comment: comment})
				continue
			}
			if strings.Index(line, "#") == 0 {
				d.Lines = append(d.Lines, DotEnvLine{Raw: raw, Comment: ""})
				continue
			}
			return nil, fmt.Errorf("Cannot parse .env line: %s", line)
		}
		if strings.HasPrefix(line, "#") {
			d.Lines = append(d.Lines, DotEnvLine{Raw: raw, Comment: strings.TrimSpace(line[1:])})
			continue
		}
		d.Lines = append(d.Lines, DotEnvLine{Raw: raw})
	}
	return d, nil
}

// splitEnvValueAndComment separates "value # comment" respecting quotes.
func splitEnvValueAndComment(s string) (string, string) {
	if !strings.Contains(s, "#") {
		return s, ""
	}
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped && quote == '"':
			escaped = false
		case c == '\\' && quote == '"':
			escaped = true
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			return s[:i], strings.TrimSpace(s[i+1:])
		}
	}
	return s, ""
}

// Index returns the position of key (-1 if absent).
func (d *DotEnv) Index(key string) int {
	for i, l := range d.Lines {
		if l.Key == key {
			return i
		}
	}
	return -1
}

// UpdateValue replaces the value of an existing key.
func (d *DotEnv) UpdateValue(key, value string) bool {
	i := d.Index(key)
	if i < 0 {
		return false
	}
	d.Lines[i].Value, d.Lines[i].Quoted = value, false
	return true
}

// Unset removes a key.
func (d *DotEnv) Unset(key string) bool {
	i := d.Index(key)
	if i < 0 {
		return false
	}
	d.Lines = append(d.Lines[:i], d.Lines[i+1:]...)
	return true
}

// Set appends a new variable at the end of the file.
func (d *DotEnv) Set(key, value string) {
	d.Lines = append(d.Lines, DotEnvLine{Key: key, Value: value})
}

// Generate renders the file (DotEnvWriter::generateContent()).
func (d *DotEnv) Generate() string {
	var b strings.Builder
	for _, l := range d.Lines {
		if !l.IsEntry() {
			b.WriteString(l.Raw)
			b.WriteString("\n")
			continue
		}
		b.WriteString(l.Key)
		b.WriteString("=")
		b.WriteString(FormatEnvValue(l.Value, l.Quoted))
		if l.Comment != "" {
			b.WriteString(" #")
			if t := strings.TrimSpace(l.Comment); t != "" && !strings.HasPrefix(t, "#") {
				b.WriteString(" ")
			}
			b.WriteString(l.Comment)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// FormatEnvValue renders a value the way DotEnvWriter does: booleans as
// true/false, integers bare, plain words unquoted, anything else double quoted.
func FormatEnvValue(v string, forceQuote bool) string {
	switch strings.ToLower(v) {
	case "true", "false":
		return strings.ToLower(v)
	}
	if reEnvInt.MatchString(v) {
		return v
	}
	if !forceQuote && (v == "" || reEnvPlain.MatchString(v)) {
		return v
	}
	return `"` + strings.ReplaceAll(v, `\`, `\\`) + `"`
}

// EnvValueIsTrue interprets a .env boolean-ish value.
func EnvValueIsTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "on", "yes", "1", "(1)":
		return true
	}
	return false
}

// EnvValueString renders a typed setting value for the .env file.
func EnvValueString(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}
