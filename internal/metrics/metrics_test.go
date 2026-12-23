package metrics_test

import (
	"bytes"
	"testing"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"github.com/edsuuu/edgeling/internal/metrics"
)

func TestMetricsExposition(t *testing.T) {
	registry := metrics.New()
	registry.Counter("edgeling_requests_total", "Requisições.", "site", "cache").Inc("a.test", "hit")
	registry.Counter("edgeling_odd_total", "Rótulo com aspas e quebra.", "value").Add(2, "a\"b\\c\nd")
	registry.Gauge("edgeling_store_bytes", "Bytes.").Set(42)

	histogram := registry.Histogram("edgeling_request_duration_seconds", "Duração.", []float64{0.1, 1})
	histogram.Observe(0.05)
	histogram.Observe(0.5)
	histogram.Observe(5)

	var output bytes.Buffer

	if _, err := registry.WriteTo(&output); err != nil {
		t.Fatal(err)
	}

	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(bytes.NewReader(output.Bytes()))

	if err != nil {
		t.Fatalf("%v\n%s", err, output.String())
	}

	if got := families["edgeling_odd_total"].GetMetric()[0]; got.GetLabel()[0].GetValue() != "a\"b\\c\nd" || got.GetCounter().GetValue() != 2 {
		t.Errorf("odd label = %v", got)
	}

	got := families["edgeling_request_duration_seconds"].GetMetric()[0].GetHistogram()

	if got.GetSampleCount() != 3 || got.GetSampleSum() != 5.55 {
		t.Errorf("histogram = %v", got)
	}

	for i, want := range []uint64{1, 2, 3} {
		if got.GetBucket()[i].GetCumulativeCount() != want {
			t.Errorf("bucket %d = %d, want %d", i, got.GetBucket()[i].GetCumulativeCount(), want)
		}
	}
}
