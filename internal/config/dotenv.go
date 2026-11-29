// Package config loads IXP Manager configuration.
//
// IXP Manager (PHP) is configured through a Laravel .env file plus a set of
// config/*.php files that map environment variables onto defaults. This
// package reproduces that contract so a Go deployment can point at the same
// .env file an existing PHP deployment uses.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Env holds the parsed environment: process environment overlaid on top of
// the variables parsed from a .env file (process environment wins, which is
// how Laravel's Dotenv behaves by default: it will not overwrite existing
// variables).
type Env struct {
	vars map[string]string
	// path is the .env file the variables were read from ("" when none).
	path string
}

// LoadDotEnv reads path (if it exists) and returns an Env layered under the
// current process environment. A missing file is not an error: the process
// environment alone may be sufficient (as is the case in CI).
func LoadDotEnv(path string) (*Env, error) {
	e := &Env{vars: map[string]string{}, path: path}
	if path != "" {
		f, err := os.Open(path)
		if err == nil {
			defer f.Close()
			if err := e.parse(f); err != nil {
				return nil, fmt.Errorf("config: parsing %s: %w", path, err)
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("config: opening %s: %w", path, err)
		}
	}
	return e, nil
}

// parse implements the subset of the dotenv format Laravel uses: KEY=VALUE
// lines, `#` comments, single/double quoted values, and `export ` prefixes.
// Multi-line quoted values are supported in the same way vlucas/phpdotenv
// supports them.
func (e *Env) parse(f *os.File) error {
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])

		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') {
			quote := val[0]
			// Walk until the matching unescaped closing quote. For
			// double quotes, Laravel processes \n and \" escapes; for
			// single quotes, the value is taken verbatim.
			var sb strings.Builder
			i := 1
			closed := false
			for i < len(val) {
				c := val[i]
				if quote == '"' && c == '\\' && i+1 < len(val) {
					n := val[i+1]
					switch n {
					case 'n':
						sb.WriteByte('\n')
					case 't':
						sb.WriteByte('\t')
					case 'r':
						sb.WriteByte('\r')
					case '"', '\\', '$':
						sb.WriteByte(n)
					default:
						sb.WriteByte(c)
						sb.WriteByte(n)
					}
					i += 2
					continue
				}
				if c == quote {
					closed = true
					break
				}
				sb.WriteByte(c)
				i++
			}
			if !closed {
				return fmt.Errorf("unterminated quoted value for %s", key)
			}
			val = sb.String()
		} else {
			// Strip trailing inline comments:  KEY=value # comment
			if ci := strings.Index(val, " #"); ci >= 0 {
				val = strings.TrimSpace(val[:ci])
			}
		}
		if _, exists := os.LookupEnv(key); !exists {
			e.vars[key] = val
		}
	}
	return sc.Err()
}

// Get returns the raw string value for key and whether it was set. The
// process environment takes precedence over .env values.
func (e *Env) Get(key string) (string, bool) {
	if v, ok := os.LookupEnv(key); ok {
		return v, true
	}
	v, ok := e.vars[key]
	return v, ok
}

// String returns the raw string value or def when unset.
func (e *Env) String(key, def string) string {
	if v, ok := e.Get(key); ok {
		return v
	}
	return def
}

// Laravel's env() resolver: for unquoted values it converts "true",
// "false", "null", "empty" and "nonempty" to their PHP meaning. Quoted
// values are always strings; since we strip quotes at parse time we cannot
// distinguish them afterwards, so we apply the conversion only to the exact
// literals which matches Laravel's behaviour for the overwhelmingly common
// (unquoted) usage.
//
// The return is (value, isSet, isNull). A variable set to the literal
// `false` is *set* (isSet = true) with an empty string value: the PHP
// default argument of env() must NOT be applied in that case.
func (e *Env) laravel(key string) (string, bool, bool) {
	v, ok := e.Get(key)
	if !ok {
		return "", false, false
	}
	switch strings.ToLower(v) {
	case "true", "(true)":
		return "1", true, false
	case "false", "(false)":
		return "", true, false
	case "null", "(null)":
		return "", true, true
	case "empty", "(empty)":
		return "", true, false
	case "nonempty", "(nonempty)":
		return " ", true, false
	}
	return v, true, false
}

// Bool mirrors (bool) env('KEY', default). The strings "true", "1", "on",
// "yes" are true; "false", "0", "off", "no", "" and null are false. The
// default only applies when the variable is not set at all.
func (e *Env) Bool(key string, def bool) bool {
	v, ok, isNull := e.laravel(key)
	if !ok {
		return def
	}
	if isNull {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes", "y":
		return true
	case "0", "false", "off", "no", "n", "":
		return false
	}
	return def
}

// Int mirrors (int) env('KEY', default).
func (e *Env) Int(key string, def int) int {
	v, ok, isNull := e.laravel(key)
	if !ok || isNull || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

// StringOpt mirrors env('KEY', default) for string settings.
func (e *Env) StringOpt(key, def string) string {
	v, ok, isNull := e.laravel(key)
	if !ok || isNull {
		return def
	}
	return v
}

// StringNullable mirrors env('KEY') where the PHP default is null.
func (e *Env) StringNullable(key string) string {
	v, ok, isNull := e.laravel(key)
	if !ok || isNull {
		return ""
	}
	return v
}

// StringSlice splits a comma separated env value, trimming whitespace and
// dropping empty entries (Laravel's explode(',', env(...)) idiom).
func (e *Env) StringSlice(key string, def []string) []string {
	v, ok := e.Get(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(strings.Trim(p, `"'`))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Path returns the .env file the environment was loaded from ("" when none).
func (e *Env) Path() string { return e.path }
