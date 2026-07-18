package hostmetrics

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Metrics struct {
	CPUPercent  float64
	MemTotal    int64
	MemFree     int64
	MemAvail    int64
	Load1       float64
	Load5       float64
	Load15      float64
}

type Collector struct {
	procPath   string
	lastCPU    cpuTime
	lastTime   time.Time
	mu         sync.Mutex
}

type cpuTime struct {
	user   uint64
	nice   uint64
	system uint64
	idle   uint64
	iowait uint64
}

func NewCollector(procPath string) *Collector {
	return &Collector{procPath: procPath}
}

func (c *Collector) Collect(_ context.Context) (Metrics, error) {
	m := Metrics{}

	cpu, err := readCPUStat(c.procPath + "/stat")
	if err == nil {
		c.mu.Lock()
		m.CPUPercent = computeHostCPU(cpu, &c.lastCPU, &c.lastTime)
		c.mu.Unlock()
	}

	memTotal, memFree, memAvail, err := readMemInfo(c.procPath + "/meminfo")
	if err == nil {
		m.MemTotal = memTotal
		m.MemFree = memFree
		m.MemAvail = memAvail
	}

	load1, load5, load15, err := readLoadAvg(c.procPath + "/loadavg")
	if err == nil {
		m.Load1 = load1
		m.Load5 = load5
		m.Load15 = load15
	}

	return m, nil
}

func readCPUStat(path string) (cpuTime, error) {
	f, err := os.Open(path)
	if err != nil {
		return cpuTime{}, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "cpu ") {
			fields := strings.Fields(line)
			if len(fields) < 5 {
				return cpuTime{}, fmt.Errorf("not enough fields in cpu line")
			}
			user, _ := strconv.ParseUint(fields[1], 10, 64)
			nice, _ := strconv.ParseUint(fields[2], 10, 64)
			system, _ := strconv.ParseUint(fields[3], 10, 64)
			idle, _ := strconv.ParseUint(fields[4], 10, 64)
			var iowait uint64
			if len(fields) > 5 {
				iowait, _ = strconv.ParseUint(fields[5], 10, 64)
			}
			return cpuTime{user, nice, system, idle, iowait}, nil
		}
	}
	return cpuTime{}, fmt.Errorf("cpu line not found")
}

func computeHostCPU(curr cpuTime, last *cpuTime, lastTime *time.Time) float64 {
	if lastTime.IsZero() {
		*last = curr
		*lastTime = time.Now()
		return 0
	}

	total := (curr.user + curr.nice + curr.system + curr.idle + curr.iowait) -
		(last.user + last.nice + last.system + last.idle + last.iowait)
	idle := (curr.idle + curr.iowait) - (last.idle + last.iowait)

	*last = curr
	*lastTime = time.Now()

	if total == 0 {
		return 0
	}
	return float64(total-idle) / float64(total) * 100
}

func readMemInfo(path string) (total, free, avail int64, _ error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		switch {
		case strings.HasPrefix(line, "MemTotal"):
			total = v * 1024
		case strings.HasPrefix(line, "MemFree"):
			free = v * 1024
		case strings.HasPrefix(line, "MemAvailable"):
			avail = v * 1024
		}
	}
	return total, free, avail, scanner.Err()
}

func readLoadAvg(path string) (float64, float64, float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return 0, 0, 0, fmt.Errorf("not enough fields in loadavg")
	}
	l1, _ := strconv.ParseFloat(fields[0], 64)
	l5, _ := strconv.ParseFloat(fields[1], 64)
	l15, _ := strconv.ParseFloat(fields[2], 64)
	return l1, l5, l15, nil
}
