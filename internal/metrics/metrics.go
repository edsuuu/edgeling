// Package metrics guarda contadores, medidores e histogramas e os escreve no formato de texto do Prometheus.
package metrics

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type Registry struct {
	mutex    sync.Mutex
	families []*family
}

type family struct {
	registry *Registry
	name     string
	help     string
	kind     string
	labels   []string
	buckets  []float64
	series   map[string]*series
}

// Em histograma, value é a soma das observações.
type series struct {
	value   float64
	count   uint64
	buckets []uint64
}

type Counter struct{ family *family }

type Gauge struct{ family *family }

type Histogram struct{ family *family }

var escaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func New() *Registry {
	return &Registry{}
}

func (r *Registry) Counter(name, help string, labels ...string) *Counter {
	return &Counter{family: r.register(name, help, "counter", nil, labels)}
}

func (r *Registry) Gauge(name, help string, labels ...string) *Gauge {
	return &Gauge{family: r.register(name, help, "gauge", nil, labels)}
}

func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) *Histogram {
	return &Histogram{family: r.register(name, help, "histogram", buckets, labels)}
}

func (c *Counter) Inc(values ...string) {
	c.Add(1, values...)
}

func (c *Counter) Add(amount float64, values ...string) {
	c.family.update(values, func(s *series) { s.value += amount })
}

func (g *Gauge) Set(value float64, values ...string) {
	g.family.update(values, func(s *series) { s.value = value })
}

func (h *Histogram) Observe(value float64, values ...string) {
	h.family.update(values, func(s *series) {
		s.value += value
		s.count++

		for i, limit := range h.family.buckets {
			if value <= limit {
				s.buckets[i]++
			}
		}
	})
}

func (r *Registry) WriteTo(w io.Writer) (int64, error) {
	var output strings.Builder

	r.mutex.Lock()

	for _, f := range r.families {
		f.write(&output)
	}

	r.mutex.Unlock()

	written, err := io.WriteString(w, output.String())

	return int64(written), err
}

func (r *Registry) register(name, help, kind string, buckets []float64, labels []string) *family {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	f := &family{registry: r, name: name, help: help, kind: kind, labels: labels, buckets: buckets, series: map[string]*series{}}
	r.families = append(r.families, f)

	return f
}

// Os valores dos rótulos viram o texto `a="x",b="y"`, que é ao mesmo tempo a chave da série e a saída.
func (f *family) update(values []string, change func(*series)) {
	pairs := make([]string, len(f.labels))

	for i, label := range f.labels {
		pairs[i] = label + `="` + escaper.Replace(values[i]) + `"`
	}

	key := strings.Join(pairs, ",")

	f.registry.mutex.Lock()
	defer f.registry.mutex.Unlock()

	s := f.series[key]

	if s == nil {
		s = &series{buckets: make([]uint64, len(f.buckets))}
		f.series[key] = s
	}

	change(s)
}

func (f *family) write(output *strings.Builder) {
	fmt.Fprintf(output, "# HELP %s %s\n# TYPE %s %s\n", f.name, f.help, f.name, f.kind)

	keys := make([]string, 0, len(f.series))

	for key := range f.series {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	for _, key := range keys {
		s := f.series[key]

		if f.kind != "histogram" {
			writeSample(output, f.name, key, s.value)

			continue
		}

		prefix := key

		if prefix != "" {
			prefix += ","
		}

		for i, limit := range f.buckets {
			writeSample(output, f.name+"_bucket", prefix+`le="`+formatNumber(limit)+`"`, float64(s.buckets[i]))
		}

		writeSample(output, f.name+"_bucket", prefix+`le="+Inf"`, float64(s.count))
		writeSample(output, f.name+"_sum", key, s.value)
		writeSample(output, f.name+"_count", key, float64(s.count))
	}
}

func writeSample(output *strings.Builder, name, labels string, value float64) {
	if labels != "" {
		labels = "{" + labels + "}"
	}

	output.WriteString(name + labels + " " + formatNumber(value) + "\n")
}

func formatNumber(value float64) string {
	return strconv.FormatFloat(value, 'g', -1, 64)
}
