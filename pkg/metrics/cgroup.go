package metrics

import (
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

// Collect the container's own cgroup v2 counters. Files absent on non-Linux
// systems are omitted; no host filesystem or Docker socket is needed.
func cgroupCollectors() []prometheus.Collector {
	var cs []prometheus.Collector
	read := func(file, key string) (float64, bool) {
		b, err := os.ReadFile("/sys/fs/cgroup/" + file)
		if err != nil {
			return 0, false
		}
		if key == "" {
			v, e := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			return v, e == nil
		}
		for _, line := range strings.Split(string(b), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[0] == key {
				v, e := strconv.ParseFloat(fields[1], 64)
				return v, e == nil
			}
		}
		return 0, false
	}
	add := func(name, help, file, key string, scale float64, counter bool) {
		if _, ok := read(file, key); !ok {
			return
		}
		f := func() float64 {
			v, ok := read(file, key)
			if !ok {
				return math.NaN()
			}
			return v * scale
		}
		if counter {
			cs = append(cs, prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help}, f))
		} else {
			cs = append(cs, prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, f))
		}
	}
	add("container_memory_usage_bytes", "Current cgroup memory usage.", "memory.current", "", 1, false)
	add("container_memory_limit_bytes", "Configured cgroup memory limit.", "memory.max", "", 1, false)
	add("container_oom_kills_total", "OOM kills in this cgroup.", "memory.events", "oom_kill", 1, true)
	add("container_cpu_throttled_seconds_total", "CPU throttling time.", "cpu.stat", "throttled_usec", 1e-6, true)
	add("container_cpu_throttled_periods_total", "CPU throttled periods.", "cpu.stat", "nr_throttled", 1, true)
	add("container_cpu_periods_total", "CPU scheduling periods.", "cpu.stat", "nr_periods", 1, true)
	return cs
}
