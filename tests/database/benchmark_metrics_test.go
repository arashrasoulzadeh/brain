package database_test

import (
	"testing"
	"time"
)

func TestScaleBenchmarkMetrics(t *testing.T) {
	samples := []time.Duration{5 * time.Millisecond, time.Millisecond, 3 * time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond}
	metrics := scaleMetrics(samples, time.Second)
	if metrics.Samples != 5 || metrics.P50MS != 3 || metrics.P95MS != 5 || metrics.P99MS != 5 || metrics.OpsPerSecond != 5 || samples[0] != 5*time.Millisecond {
		t.Fatalf("unexpected summary: %+v", metrics)
	}
	for _, dsn := range []string{"postgres://localhost/brain_benchmark?sslmode=disable", "postgresql://127.0.0.1:5432/brain_benchmark"} {
		if _, err := scaleURL(dsn); err != nil {
			t.Fatalf("local benchmark URL rejected: %v", err)
		}
	}
	for _, dsn := range []string{"", "postgres://db/brain_benchmark", "postgres://localhost/production", "postgres://localhost/brain_benchmark?host=remote", "postgres://localhost/brain_benchmark?dbname=production"} {
		if _, err := scaleURL(dsn); err == nil {
			t.Fatal("unsafe benchmark URL accepted")
		}
	}
}
