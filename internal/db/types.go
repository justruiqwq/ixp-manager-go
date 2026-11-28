package db

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The Null* types below mirror Eloquent's behaviour when a nullable column
// is serialised: present as a plain value, or as JSON null. They implement
// sql.Scanner, driver.Valuer and json.Marshaler so they can be used directly
// on struct fields with sqlx.

// NullString is a nullable VARCHAR/TEXT column.
type NullString struct {
	String string
	Valid  bool
}

// StringOrNull returns a NullString holding s (Valid when s != "").
func StringOrNull(s string) NullString { return NullString{String: s, Valid: s != ""} }

// NullStringFrom returns a NullString holding s (Valid = true).
func NullStringFrom(s string) NullString { return NullString{String: s, Valid: true} }

func (n *NullString) Scan(v any) error {
	if v == nil {
		n.String, n.Valid = "", false
		return nil
	}
	n.Valid = true
	switch t := v.(type) {
	case []byte:
		n.String = string(t)
	case string:
		n.String = t
	default:
		return fmt.Errorf("db.NullString: cannot scan %T", v)
	}
	return nil
}

func (n NullString) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.String, nil
}

func (n NullString) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.String)
}

func (n *NullString) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		n.String, n.Valid = "", false
		return nil
	}
	if err := json.Unmarshal(b, &n.String); err != nil {
		return err
	}
	n.Valid = true
	return nil
}

// Or returns the underlying string or def when NULL.
func (n NullString) Or(def string) string {
	if !n.Valid {
		return def
	}
	return n.String
}

// NullInt64 is a nullable integer column.
type NullInt64 struct {
	Int64 int64
	Valid bool
}

// Int64OrNull returns a NullInt64 holding v (Valid when v != 0).
func Int64OrNull(v int64) NullInt64 { return NullInt64{Int64: v, Valid: v != 0} }

// Int64From returns a NullInt64 holding v (Valid = true).
func Int64From(v int64) NullInt64 { return NullInt64{Int64: v, Valid: true} }

func (n *NullInt64) Scan(v any) error {
	if v == nil {
		n.Int64, n.Valid = 0, false
		return nil
	}
	n.Valid = true
	switch t := v.(type) {
	case int64:
		n.Int64 = t
	case int:
		n.Int64 = int64(t)
	case int32:
		n.Int64 = int64(t)
	case uint64:
		n.Int64 = int64(t)
	case []byte:
		p, err := strconv.ParseInt(strings.TrimSpace(string(t)), 10, 64)
		if err != nil {
			return fmt.Errorf("db.NullInt64: %w", err)
		}
		n.Int64 = p
	case string:
		p, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		if err != nil {
			return fmt.Errorf("db.NullInt64: %w", err)
		}
		n.Int64 = p
	default:
		return fmt.Errorf("db.NullInt64: cannot scan %T", v)
	}
	return nil
}

func (n NullInt64) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.Int64, nil
}

func (n NullInt64) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.Int64)
}

func (n *NullInt64) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		n.Int64, n.Valid = 0, false
		return nil
	}
	if err := json.Unmarshal(b, &n.Int64); err != nil {
		return err
	}
	n.Valid = true
	return nil
}

// Or returns the underlying int or def when NULL.
func (n NullInt64) Or(def int64) int64 {
	if !n.Valid {
		return def
	}
	return n.Int64
}

// NullFloat64 is a nullable decimal/float column.
type NullFloat64 struct {
	Float64 float64
	Valid   bool
}

func (n *NullFloat64) Scan(v any) error {
	if v == nil {
		n.Float64, n.Valid = 0, false
		return nil
	}
	n.Valid = true
	switch t := v.(type) {
	case float64:
		n.Float64 = t
	case float32:
		n.Float64 = float64(t)
	case int64:
		n.Float64 = float64(t)
	case []byte:
		f, err := strconv.ParseFloat(strings.TrimSpace(string(t)), 64)
		if err != nil {
			return fmt.Errorf("db.NullFloat64: %w", err)
		}
		n.Float64 = f
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return fmt.Errorf("db.NullFloat64: %w", err)
		}
		n.Float64 = f
	default:
		return fmt.Errorf("db.NullFloat64: cannot scan %T", v)
	}
	return nil
}

func (n NullFloat64) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.Float64, nil
}

func (n NullFloat64) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.Float64)
}

// NullBool models a TINYINT(1) boolean column.
type NullBool struct {
	Bool  bool
	Valid bool
}

func (n *NullBool) Scan(v any) error {
	if v == nil {
		n.Bool, n.Valid = false, false
		return nil
	}
	n.Valid = true
	switch t := v.(type) {
	case bool:
		n.Bool = t
	case int64:
		n.Bool = t != 0
	case int:
		n.Bool = t != 0
	case []byte:
		if len(t) > 0 {
			n.Bool = t[0] == '1' || strings.EqualFold(string(t), "true")
		}
	case string:
		n.Bool = t == "1" || strings.EqualFold(t, "true")
	default:
		return fmt.Errorf("db.NullBool: cannot scan %T", v)
	}
	return nil
}

func (n NullBool) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	if n.Bool {
		return int64(1), nil
	}
	return int64(0), nil
}

func (n NullBool) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	if n.Bool {
		return []byte("true"), nil
	}
	return []byte("false"), nil
}

// NullTime is a nullable DATETIME column. Values are scanned in the
// connection's loc (UTC) and serialised to JSON the way Laravel's Carbon
// does: ISO-8601 in UTC with microsecond precision.
type NullTime struct {
	Time  time.Time
	Valid bool
}

// LaravelJSONLayout is the layout Eloquent uses when serialising dates to
// JSON (Carbon::toJSON()): 2024-01-06T13:43:19.000000Z
const LaravelJSONLayout = "2006-01-02T15:04:05.000000Z07:00"

// DBLayout is the layout used when sending dates to MySQL.
const DBLayout = "2006-01-02 15:04:05"

func (n *NullTime) Scan(v any) error {
	if v == nil {
		n.Time, n.Valid = time.Time{}, false
		return nil
	}
	switch t := v.(type) {
	case time.Time:
		n.Time, n.Valid = t.UTC(), true
	case []byte:
		p, err := parseDBTime(string(t))
		if err != nil {
			return fmt.Errorf("db.NullTime: %w", err)
		}
		n.Time, n.Valid = p, true
	case string:
		p, err := parseDBTime(t)
		if err != nil {
			return fmt.Errorf("db.NullTime: %w", err)
		}
		n.Time, n.Valid = p, true
	default:
		return fmt.Errorf("db.NullTime: cannot scan %T", v)
	}
	return nil
}

func parseDBTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{DBLayout, "2006-01-02 15:04:05.999999", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("unparseable datetime: " + s)
}

func (n NullTime) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.Time.UTC().Format(DBLayout), nil
}

func (n NullTime) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.Time.UTC().Format(LaravelJSONLayout))
}

func (n *NullTime) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		n.Time, n.Valid = time.Time{}, false
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	for _, layout := range []string{time.RFC3339, LaravelJSONLayout, DBLayout, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			n.Time, n.Valid = t.UTC(), true
			return nil
		}
	}
	return fmt.Errorf("db.NullTime: unparseable %q", s)
}

// Or returns the underlying time or def when NULL.
func (n NullTime) Or(def time.Time) time.Time {
	if !n.Valid {
		return def
	}
	return n.Time
}

// Time is a non-nullable DATETIME column with Laravel style JSON output.
type Time struct {
	time.Time
}

func (t *Time) Scan(v any) error {
	var n NullTime
	if err := n.Scan(v); err != nil {
		return err
	}
	t.Time = n.Time
	return nil
}

func (t Time) Value() (driver.Value, error) {
	return t.Time.UTC().Format(DBLayout), nil
}

func (t Time) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.Time.UTC().Format(LaravelJSONLayout))
}

func (t *Time) UnmarshalJSON(b []byte) error {
	var n NullTime
	if err := n.UnmarshalJSON(b); err != nil {
		return err
	}
	t.Time = n.Time
	return nil
}

// Date is a DATE column (no time part) serialised as Y-m-d.
type Date struct {
	time.Time
	Valid bool
}

func (d *Date) Scan(v any) error {
	if v == nil {
		d.Time, d.Valid = time.Time{}, false
		return nil
	}
	var n NullTime
	if err := n.Scan(v); err != nil {
		return err
	}
	d.Time, d.Valid = n.Time, true
	return nil
}

func (d Date) Value() (driver.Value, error) {
	if !d.Valid {
		return nil, nil
	}
	return d.Time.Format("2006-01-02"), nil
}

func (d Date) MarshalJSON() ([]byte, error) {
	if !d.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(d.Time.Format("2006-01-02"))
}

// Now returns the current UTC time truncated to seconds (MySQL DATETIME
// has no sub-second precision).
func Now() time.Time { return time.Now().UTC().Truncate(time.Second) }

// ParseDate parses a Y-m-d string into UTC midnight.
func ParseDate(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", strings.TrimSpace(s), time.UTC)
}

// ParseDateTime parses a Y-m-d H:i:s string into UTC.
func ParseDateTime(s string) (time.Time, error) {
	return parseDBTime(s)
}
