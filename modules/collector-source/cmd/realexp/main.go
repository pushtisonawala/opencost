// Compares what the collector would store for a bursty container against its
// true 1s CPU usage. Run burner.yaml on a cluster, record with:
//
//	kubectl logs -f burner > truth.csv & bash poll_kubelet.sh kubelet.csv 720
//
// then: go run ./cmd/realexp <dir with truth.csv and kubelet.csv>
package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/opencost/opencost/modules/collector-source/pkg/metric/aggregator"
)

type point struct {
	t time.Time
	v float64
}

func readCSV(path string, valCol int, scale float64) []point {
	f, _ := os.Open(path)
	defer f.Close()
	rows, _ := csv.NewReader(f).ReadAll()
	var out []point
	for _, r := range rows[1:] {
		ts, _ := strconv.ParseFloat(r[0], 64)
		v, _ := strconv.ParseFloat(r[valCol], 64)
		out = append(out, point{time.Unix(0, int64(ts*1e9)), v / scale})
	}
	return out
}

// rates turns a cumulative CPU-seconds counter into cores used per interval.
func rates(c []point) []point {
	var out []point
	for i := 1; i < len(c); i++ {
		dt := c[i].t.Sub(c[i-1].t).Seconds()
		if dt <= 0 {
			continue
		}
		out = append(out, point{c[i].t, (c[i].v - c[i-1].v) / dt})
	}
	return out
}

// every keeps one counter sample per interval, like a scraper running at that interval.
func every(c []point, interval time.Duration) []point {
	var out []point
	var next time.Time
	for _, p := range c {
		if next.IsZero() || !p.t.Before(next) {
			out = append(out, p)
			next = p.t.Add(interval)
		}
	}
	return out
}

func exactQ(vals []float64, q float64) float64 {
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	i := int(math.Ceil(q*float64(len(s)))) - 1
	if i < 0 {
		i = 0
	}
	return s[i]
}

type row struct {
	name                    string
	avg, p50, p95, p99, max float64
	samples                 int
}

func summarize(name string, r []point) row {
	avg := aggregator.AverageOverTime(nil)
	mx := aggregator.MaxOverTime(nil)
	qs := aggregator.QuantilesOverTime(0.5, 0.95, 0.99, 1)(nil)
	for _, p := range r {
		avg.Update(p.v, p.t, nil)
		mx.Update(p.v, p.t, nil)
		qs.Update(p.v, p.t, nil)
	}
	q := qs.Value()
	return row{name, avg.Value()[0].Value, q[0].Value, q[1].Value, q[2].Value, mx.Value()[0].Value, len(r)}
}

func main() {
	dir := os.Args[1]
	truth := readCSV(dir+"/truth.csv", 1, 1e6)
	kubelet := readCSV(dir+"/kubelet.csv", 1, 1)

	tr := rates(truth)
	var tv []float64
	for _, p := range tr {
		tv = append(tv, p.v)
	}
	fmt.Printf("window: %.0f s, true 1s samples: %d\n\n", tr[len(tr)-1].t.Sub(tr[0].t).Seconds(), len(tr))
	fmt.Printf("%-46s %7s %7s %7s %7s %7s %5s\n", "source (cores)", "avg", "p50", "p95", "p99", "max", "n")
	fmt.Printf("%-46s %7.3f %7.3f %7.3f %7.3f %7.3f %5d\n", "exact, true 1s usage (cgroup)",
		mean(tv), exactQ(tv, .5), exactQ(tv, .95), exactQ(tv, .99), exactQ(tv, 1), len(tv))
	for _, r := range []row{
		summarize("sketch on true 1s usage", tr),
		summarize("kubelet scraped every 30s (today)", rates(every(kubelet, 30*time.Second))),
		summarize("kubelet scraped every 1s", rates(dedupe(kubelet))),
	} {
		fmt.Printf("%-46s %7.3f %7.3f %7.3f %7.3f %7.3f %5d\n", r.name, r.avg, r.p50, r.p95, r.p99, r.max, r.samples)
	}
}

// dedupe drops repeated counter values (cAdvisor serves the same value until it refreshes).
func dedupe(c []point) []point {
	var out []point
	for i, p := range c {
		if i == 0 || p.v != c[i-1].v {
			out = append(out, p)
		}
	}
	return out
}

func mean(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t / float64(len(v))
}
