package grapher

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrFile mirrors Utils\Grapher\FileError.
var ErrFile = errors.New("grapher: file error")

// ---------------------------------------------------------------------------
// MRTG log files (Utils\Grapher\Mrtg)
// ---------------------------------------------------------------------------

// ParseMRTGLog parses an MRTG .log file: whitespace separated lines of
// "ts avgIn avgOut maxIn maxOut" newest first; the first record is dropped
// (it is the "last updated" line).
func ParseMRTGLog(path string) ([]DataPoint, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w: could not open: %s", ErrFile, path)
	}
	defer f.Close()
	var rows []DataPoint
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 3 {
			continue
		}
		var dp DataPoint
		for i := 0; i < 5; i++ {
			if i >= len(fields) {
				break
			}
			v, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				v = 0
			}
			dp[i] = v
		}
		rows = append(rows, dp)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[1:], nil // drop first record
}

// WindowData selects rows within [start, end] from newest-first rows and
// returns them oldest-first. When bits is true the counters are ×8.
func WindowData(rows []DataPoint, start, end int64, bits bool) []DataPoint {
	out := make([]DataPoint, 0, len(rows))
	// rows are newest first; walk backwards to emit oldest first.
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		ts := int64(r[0])
		if ts < start || ts > end {
			continue
		}
		if bits {
			for k := 1; k < 5; k++ {
				r[k] *= 8
			}
		}
		out = append(out, r)
	}
	return out
}

// PeriodWindow returns the [start, end] unix window for a graph.
func PeriodWindow(g *Graph, now time.Time) (int64, int64) {
	if g.Period == PeriodCustom {
		return g.PeriodStart.Unix(), g.PeriodEnd.Unix()
	}
	end := now.Unix()
	return end - int64(g.PeriodSeconds()), end
}

// ---------------------------------------------------------------------------
// rrdtool CLI wrapper (Utils\Grapher\Rrd)
// ---------------------------------------------------------------------------

// RRDTool is the path to the rrdtool binary.
var RRDTool = "rrdtool"

// RRDFetch holds AVERAGE and MAX series.
type RRDFetch struct {
	Start, End, Step int64
	Timestamps       []int64
	AvgIn, AvgOut    []float64
	MaxIn, MaxOut    []float64
}

// RRDData fetches AVERAGE and MAX for the two DS columns and returns data
// points. dsIn/dsOut are the DS names ("ds0"/"ds1" for mrtg, else
// "traffic_in"/"traffic_out"). NaNs become 0; bits multiplies by 8.
func RRDData(ctx context.Context, file string, start, end int64, dsIn, dsOut string, bits bool) ([]DataPoint, error) {
	avg, err := rrdFetch(ctx, file, "AVERAGE", start, end, dsIn, dsOut)
	if err != nil {
		return nil, err
	}
	max, err := rrdFetch(ctx, file, "MAX", start, end, dsIn, dsOut)
	if err != nil {
		return nil, err
	}
	// Index MAX by timestamp.
	maxIdx := map[int64][2]float64{}
	for i, ts := range max.Timestamps {
		maxIdx[ts] = [2]float64{max.MaxIn[i], max.MaxOut[i]}
	}
	out := make([]DataPoint, 0, len(avg.Timestamps))
	mult := 1.0
	if bits {
		mult = 8
	}
	now := time.Now().Unix()
	for i, ts := range avg.Timestamps {
		// Skip a trailing all-zero sample within one step of now (the
		// PHP Rrd utility does the same to avoid a bogus current sample).
		if ts+avg.Step >= now && avg.AvgIn[i] == 0 && avg.AvgOut[i] == 0 {
			continue
		}
		m := maxIdx[ts]
		out = append(out, DataPoint{float64(ts), avg.AvgIn[i] * mult, avg.AvgOut[i] * mult, m[0] * mult, m[1] * mult})
	}
	return out, nil
}

// rrdFetch runs `rrdtool fetch` and extracts the two DS columns.
func rrdFetch(ctx context.Context, file, cf string, start, end int64, dsIn, dsOut string) (*RRDFetch, error) {
	args := []string{"fetch", file, cf, "--start", strconv.FormatInt(start, 10), "--end", strconv.FormatInt(end, 10), "--json"}
	out, err := runRRD(ctx, args...)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Meta struct {
			Start int64 `json:"start"`
			End   int64 `json:"end"`
			Step  int64 `json:"step"`
		} `json:"meta"`
		Data map[string]map[string]*float64 `json:"data"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("grapher: rrd fetch %s: %w", file, err)
	}
	inIdx, outIdx := -1, -1
	for i, k := range []string{dsIn, dsOut} {
		_ = i
		for _, row := range doc.Data {
			if _, ok := row[k]; ok {
				if i == 0 {
					inIdx = 0
				} else {
					outIdx = 0
				}
				break
			}
		}
	}
	// Collect timestamps sorted.
	var ts []int64
	for k := range doc.Data {
		n, err := strconv.ParseInt(k, 10, 64)
		if err != nil {
			continue
		}
		ts = append(ts, n)
	}
	sortInt64(ts)
	f := &RRDFetch{Start: doc.Meta.Start, End: doc.Meta.End, Step: doc.Meta.Step, Timestamps: ts}
	for _, t := range ts {
		row := doc.Data[strconv.FormatInt(t, 10)]
		f.AvgIn = append(f.AvgIn, val(row[dsIn]))
		f.AvgOut = append(f.AvgOut, val(row[dsOut]))
		f.MaxIn = append(f.MaxIn, val(row[dsIn]))
		f.MaxOut = append(f.MaxOut, val(row[dsOut]))
	}
	_ = inIdx
	_ = outIdx
	return f, nil
}

func val(p *float64) float64 {
	if p == nil || math.IsNaN(*p) {
		return 0
	}
	return *p
}

func sortInt64(s []int64) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

func runRRD(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, RRDTool, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("grapher: rrdtool %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// RRDGraph renders a PNG with the IXP Manager option set (Utils\Grapher\Rrd::png).
func RRDGraph(ctx context.Context, file string, dsIn, dsOut string, start, end int64, title, vlabel, watermark string, bits bool, separatedMaxima bool) ([]byte, error) {
	tmp, err := os.CreateTemp("", "ixpm-graph-*.png")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	mult := "1"
	if bits {
		mult = "8"
	}
	args := []string{"graph", tmpPath,
		"--width=600", "--height=150", "--slope-mode",
		"--start", strconv.FormatInt(start, 10), "--end", strconv.FormatInt(end, 10),
		"--lower-limit=0", "--title=" + title, "--vertical-label=" + vlabel, "--watermark=" + watermark,
		"--font=TITLE:10:Times", "--font=WATERMARK:8:Times", "--font=LEGEND:8:Courier", "--font=AXIS:6:Courier", "--font=UNIT:6:Courier",
		"DEF:a=" + file + ":" + dsIn + ":AVERAGE",
		"DEF:b=" + file + ":" + dsIn + ":MAX",
		"DEF:c=" + file + ":" + dsOut + ":AVERAGE",
		"DEF:d=" + file + ":" + dsOut + ":MAX",
		"CDEF:cdefa=a," + mult + ",*", "CDEF:cdefb=b," + mult + ",*", "CDEF:cdefc=c," + mult + ",*", "CDEF:cdefd=d," + mult + ",*",
		"VDEF:last_in=cdefa,LAST", "VDEF:last_out=cdefc,LAST",
		"VDEF:max_in=cdefb,MAXIMUM", "VDEF:max_out=cdefd,MAXIMUM",
		"VDEF:avg_in=cdefb,AVERAGE", "VDEF:avg_out=cdefd,AVERAGE",
		"COMMENT:Out",
	}
	if separatedMaxima {
		args = append(args, "AREA:cdefd#006600:Peak", "AREA:cdefc#00CF00:Avg")
	} else {
		args = append(args, "AREA:cdefc#00CF00:Max")
	}
	args = append(args,
		"GPRINT:avg_out:%6.2lf%s", `GPRINT:last_out:\tCur\: %6.2lf%s\l`,
		"COMMENT:In ",
	)
	if separatedMaxima {
		args = append(args, "LINE1:cdefb#ff00ff:Peak", "LINE2:cdefa#002A97FF:Avg")
	} else {
		args = append(args, "LINE2:cdefa#002A97FF:Max")
	}
	args = append(args, `COMMENT:\s`)
	if _, err := runRRD(ctx, args...); err != nil {
		return nil, err
	}
	return os.ReadFile(tmpPath)
}

// RRDFile copies a remote (http) RRD locally if needed and returns the
// local path (Utils\Grapher\Rrd::getLocalCopy).
func RRDFile(ctx context.Context, path, cacheDir, key string, httpGet func(ctx context.Context, url string) ([]byte, error)) (string, error) {
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("%w: could not open: %s", ErrFile, path)
		}
		return path, nil
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	local := filepath.Join(cacheDir, "ixp-utils-rrd-"+sanitize(key)+".rrd")
	if st, err := os.Stat(local); err == nil && time.Since(st.ModTime()) < 300*time.Second {
		return local, nil
	}
	b, err := httpGet(ctx, path)
	if err != nil {
		return "", fmt.Errorf("%w: could not create local RRD copy: %v", ErrFile, err)
	}
	if err := os.WriteFile(local, b, 0o644); err != nil {
		return "", fmt.Errorf("%w: could not create local RRD copy", ErrFile)
	}
	return local, nil
}

func sanitize(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}
