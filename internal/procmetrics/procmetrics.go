package procmetrics

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultPageSize     = 4096
	clockTicksPerSecond = 100
)

type Metrics struct {
	CPUPercent   float64
	RSSBytes     int64
	VSizeBytes   int64
	Threads      int64
	OpenFDs      int64
	IOReadBytes  int64
	IOWriteBytes int64
}

type Collector struct {
	pid       int
	procPath  string
	pageSize  int64
	lastUTime uint64
	lastSTime uint64
	lastTime  time.Time
	mu        sync.Mutex
}

func NewCollector(pid int, procPath string) *Collector {
	if procPath == "" {
		procPath = "/proc"
	}
	return &Collector{
		pid:      pid,
		procPath: procPath,
		pageSize: defaultPageSize,
	}
}

func (c *Collector) Collect(_ context.Context) (Metrics, error) {
	path := fmt.Sprintf("%s/%d/stat", c.procPath, c.pid)
	file, err := os.Open(path)
	if err != nil {
		return Metrics{}, err
	}
	defer file.Close()

	var statName string
	if _, err := fmt.Fscanf(file, "%s", &statName); err != nil {
		return Metrics{}, err
	}
	if _, err := file.Seek(0, 0); err != nil {
		return Metrics{}, err
	}

	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		return Metrics{}, fmt.Errorf("read %s: empty", path)
	}
	line := scanner.Text()

	st, err := parseStat(line)
	if err != nil {
		return Metrics{}, err
	}

	c.mu.Lock()
	cpuPercent := computeCPUPercent(st.utime, st.stime, &c.lastUTime, &c.lastSTime, &c.lastTime)
	c.mu.Unlock()

	fds := countOpenFDs(c.pid, c.procPath)
	ioRead, ioWrite := readIO(c.pid, c.procPath)

	return Metrics{
		CPUPercent:   cpuPercent,
		RSSBytes:     st.rss * c.pageSize,
		VSizeBytes:   st.vsize,
		Threads:      st.threads,
		OpenFDs:      fds,
		IOReadBytes:  ioRead,
		IOWriteBytes: ioWrite,
	}, nil
}

type statResult struct {
	utime   uint64
	stime   uint64
	rss     int64
	vsize   int64
	threads int64
}

func parseStat(line string) (statResult, error) {
	idx := strings.LastIndex(line, ")")
	if idx < 0 {
		return statResult{}, fmt.Errorf("invalid stat format")
	}
	fields := strings.Fields(line[idx+2:])
	if len(fields) < 23 {
		return statResult{}, fmt.Errorf("not enough fields in stat")
	}

	utime, err := strconv.ParseUint(fields[11], 10, 64)
	if err != nil {
		return statResult{}, err
	}
	stime, err := strconv.ParseUint(fields[12], 10, 64)
	if err != nil {
		return statResult{}, err
	}
	rss, err := strconv.ParseInt(fields[21], 10, 64)
	if err != nil {
		return statResult{}, err
	}
	vsize, err := strconv.ParseInt(fields[20], 10, 64)
	if err != nil {
		return statResult{}, err
	}
	threads, err := strconv.ParseInt(fields[17], 10, 64)
	if err != nil {
		return statResult{}, err
	}

	return statResult{
		utime:   utime,
		stime:   stime,
		rss:     rss,
		vsize:   vsize,
		threads: threads,
	}, nil
}

func countOpenFDs(pid int, procPath string) int64 {
	entries, err := os.ReadDir(fmt.Sprintf("%s/%d/fd", procPath, pid))
	if err != nil {
		return 0
	}
	return int64(len(entries))
}

func readIO(pid int, procPath string) (readBytes, writeBytes int64) {
	f, err := os.Open(fmt.Sprintf("%s/%d/io", procPath, pid))
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "rchar:"):
			readBytes = parseIOField(line)
		case strings.HasPrefix(line, "wchar:"):
			writeBytes = parseIOField(line)
		}
	}
	return readBytes, writeBytes
}

func parseIOField(line string) int64 {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0
	}
	v, _ := strconv.ParseInt(parts[1], 10, 64)
	return v
}

func computeCPUPercent(utime, stime uint64, lastUTime, lastSTime *uint64, lastTime *time.Time) float64 {
	if !lastTime.IsZero() {
		elapsed := time.Since(*lastTime).Seconds()
		if elapsed > 0 {
			deltaTicks := float64((utime + stime) - (*lastUTime + *lastSTime))
			cpuSeconds := deltaTicks / clockTicksPerSecond
			usage := (cpuSeconds / elapsed) * 100
			if usage < 0 {
				usage = 0
			}
			if math.IsInf(usage, 0) || math.IsNaN(usage) {
				usage = 0
			}
			*lastUTime = utime
			*lastSTime = stime
			*lastTime = time.Now()
			return usage
		}
	}

	*lastUTime = utime
	*lastSTime = stime
	*lastTime = time.Now()
	return 0
}
