package grapher

import "time"

// Statistics mirrors IXP\Services\Grapher\Statistics.
type Statistics struct {
	TotalIn    float64    `json:"totalin"`
	TotalOut   float64    `json:"totalout"`
	CurIn      float64    `json:"curin"`
	CurOut     float64    `json:"curout"`
	AverageIn  float64    `json:"averagein"`
	AverageOut float64    `json:"averageout"`
	MaxIn      float64    `json:"maxin"`
	MaxOut     float64    `json:"maxout"`
	MaxInAt    *time.Time `json:"maxinat"`
	MaxOutAt   *time.Time `json:"maxoutat"`
}

// ComputeStatistics derives the statistics from a data series (oldest
// first) exactly as the PHP Statistics::process() does.
func ComputeStatistics(data []DataPoint) Statistics {
	var s Statistics
	var firstTs, lastTs int64
	var prevTs int64
	for i, r := range data {
		ts := int64(r[0])
		if i == 0 {
			firstTs = ts
		}
		if i > 0 {
			s.TotalIn += float64(ts-prevTs) * r[1]
			s.TotalOut += float64(ts-prevTs) * r[2]
		}
		prevTs = ts
		lastTs = ts
		if r[3] > s.MaxIn {
			s.MaxIn = r[3]
			t := time.Unix(ts, 0).UTC()
			s.MaxInAt = &t
		}
		if r[4] > s.MaxOut {
			s.MaxOut = r[4]
			t := time.Unix(ts, 0).UTC()
			s.MaxOutAt = &t
		}
	}
	if n := len(data); n > 0 {
		s.CurIn = data[n-1][1]
		s.CurOut = data[n-1][2]
	}
	totalTime := lastTs - firstTs
	if totalTime <= 0 {
		totalTime = 1
	}
	s.AverageIn = s.TotalIn / float64(totalTime)
	s.AverageOut = s.TotalOut / float64(totalTime)
	return s
}

// All returns the statistics as a map with the PHP keys.
func (s Statistics) All() map[string]any {
	return map[string]any{
		"totalin": s.TotalIn, "totalout": s.TotalOut, "curin": s.CurIn, "curout": s.CurOut,
		"averagein": s.AverageIn, "averageout": s.AverageOut, "maxin": s.MaxIn, "maxout": s.MaxOut,
		"maxinat": s.MaxInAt, "maxoutat": s.MaxOutAt,
	}
}
