package database_test

import (
	"errors"
	"math"
	"net/url"
	"sort"
	"time"
)

// A scale run is intentionally restricted to a dedicated local test database.
func scaleURL(dsn string) (*url.URL, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Path != "/brain_benchmark" || u.Fragment != "" {
		return nil, errors.New("benchmark requires a local brain_benchmark URL")
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return nil, errors.New("benchmark requires a loopback PostgreSQL host")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("invalid benchmark URL options")
	}
	for key, values := range q {
		if key != "sslmode" || len(values) != 1 {
			return nil, errors.New("unsupported benchmark URL option")
		}
	}
	return u, nil
}

type scaleSummary struct {
	Samples      int     `json:"samples"`
	P50MS        float64 `json:"p50_ms"`
	P95MS        float64 `json:"p95_ms"`
	P99MS        float64 `json:"p99_ms"`
	OpsPerSecond float64 `json:"ops_per_second"`
}

func scaleMetrics(samples []time.Duration, elapsed time.Duration) scaleSummary {
	ordered := append([]time.Duration(nil), samples...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	if len(ordered) == 0 || elapsed <= 0 {
		return scaleSummary{}
	}
	percentile := func(p float64) float64 {
		return float64(ordered[int(math.Ceil(p*float64(len(ordered))))-1]) / float64(time.Millisecond)
	}
	return scaleSummary{len(ordered), percentile(.50), percentile(.95), percentile(.99), float64(len(ordered)) / elapsed.Seconds()}
}
