package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"ixpm/internal/app"
	"ixpm/internal/services/grapher"
	"ixpm/internal/services/nagios"
)

// Handler groups the API v4 controllers.
type Handler struct {
	App    *app.App
	Nagios *nagios.Generator
	// ipError carries the last setIp() failure message within a request.
	ipError string
}

// New builds the handler.
func New(a *app.App) *Handler {
	return &Handler{App: a, Nagios: nagios.New(a.Store)}
}

// urlParam reads a chi URL parameter.
func urlParam(r *http.Request, name string) string { return chi.URLParam(r, name) }

// paramInt reads an integer URL parameter (0 when absent/invalid).
func paramInt(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(urlParam(r, name)), 10, 64)
	return n
}

// httpGet performs a GET with the IXP Manager user agent.
func (h *Handler) httpGet(ctx context.Context, url string) ([]byte, error) {
	return h.httpGetUA(ctx, url, "IXP-Manager/"+app.ApplicationVersion)
}

// httpGetUA performs a GET with a custom user agent.
func (h *Handler) httpGetUA(ctx context.Context, url, ua string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return io.ReadAll(resp.Body)
}

// statsOverallByMonth backs StatisticsController@overallByMonth.
func (h *Handler) statsOverallByMonth(ctx context.Context) ([]map[string]any, error) {
	// The upstream endpoint never fails on missing graph data: the buckets
	// are pre-filled with zero and only updated from available samples.
	var data []grapher.DataPoint
	if g := grapher.FromContext(ctx); g != nil {
		data, _ = g.IXPData(ctx, grapher.PeriodYear)
	}
	now := time.Now().UTC()
	// Six buckets from five months ago through this month.
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -5, 0)
	type bucket struct {
		start, end time.Time
		max        float64
	}
	buckets := make([]bucket, 0, 6)
	for m := start; m.Before(now); m = m.AddDate(0, 1, 0) {
		buckets = append(buckets, bucket{start: m, end: m.AddDate(0, 1, -1).Add(23*time.Hour + 59*time.Minute + 59*time.Second)})
	}
	for _, row := range data {
		ts := time.Unix(int64(row[0]), 0).UTC()
		for i := range buckets {
			if !ts.Before(buckets[i].start) && !ts.After(buckets[i].end) {
				if row[3] > buckets[i].max {
					buckets[i].max = row[3]
				}
				if row[4] > buckets[i].max {
					buckets[i].max = row[4]
				}
				break
			}
		}
	}
	out := make([]map[string]any, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, map[string]any{
			"start": b.start.Format("2006-01-02T15:04:05Z"), "startTs": b.start.Unix(),
			"end": b.end.Format("2006-01-02T15:04:05Z"), "endTs": b.end.Unix(),
			"max": int64(b.max),
		})
	}
	return out, nil
}

// timeNowUnix is the current unix time (split out for tests).
func timeNowUnix() int64 { return time.Now().Unix() }

// regexpMatch reports whether s matches the regex (anchored by the caller).
func regexpMatch(pattern, s string) bool {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}
	return re.MatchString(s)
}

// formatInt is fmt.Sprint for ints used in templates.
func formatInt(v int64) string { return strconv.FormatInt(v, 10) }
