package hostmetrics

import (
	"math"
	"os"
	"testing"
	"time"
)

func TestComputeHostCPU(t *testing.T) {
	var last cpuTime
	var lastTime time.Time

	curr := cpuTime{user: 100, nice: 10, system: 50, idle: 800, iowait: 5}

	t.Run("first call returns 0", func(t *testing.T) {
		got := computeHostCPU(curr, &last, &lastTime)
		if got != 0 {
			t.Errorf("got %f, want 0", got)
		}
		if last != curr {
			t.Errorf("last state was not saved")
		}
	})

	t.Run("second call with same values returns 0", func(t *testing.T) {
		got := computeHostCPU(curr, &last, &lastTime)
		if got != 0 {
			t.Errorf("got %f, want 0", got)
		}
	})

	t.Run("incremental usage is computed", func(t *testing.T) {
		next := cpuTime{user: 200, nice: 10, system: 100, idle: 800, iowait: 40}
		got := computeHostCPU(next, &last, &lastTime)
		want := 150.0 / 185.0 * 100
		if math.Abs(got-want) > 0.001 {
			t.Errorf("got %f, want %f", got, want)
		}
	})

	t.Run("partial usage", func(t *testing.T) {
		last = cpuTime{}
		lastTime = time.Time{}

		curr := cpuTime{user: 100, nice: 0, system: 50, idle: 800, iowait: 50}
		computeHostCPU(curr, &last, &lastTime)

		next := cpuTime{user: 150, nice: 0, system: 50, idle: 800, iowait: 50}
		got := computeHostCPU(next, &last, &lastTime)
		want := 100.0
		if math.Abs(got-want) > 0.001 {
			t.Errorf("got %f, want %f", got, want)
		}
	})

	t.Run("idle system", func(t *testing.T) {
		last = cpuTime{}
		lastTime = time.Time{}

		curr := cpuTime{user: 1000, nice: 10, system: 500, idle: 8000, iowait: 50}
		computeHostCPU(curr, &last, &lastTime)

		// old total=9560, new total=9662, delta total=102
		// old idle=8050, new idle=8150, delta idle=100
		// delta busy=2, percent=2/102*100≈1.96
		next := cpuTime{user: 1002, nice: 10, system: 500, idle: 8100, iowait: 50}
		got := computeHostCPU(next, &last, &lastTime)
		want := 2.0 / 102.0 * 100
		if math.Abs(got-want) > 0.001 {
			t.Errorf("got %f, want %f", got, want)
		}
	})
}

func TestReadCPUStat(t *testing.T) {
	t.Run("valid cpu line", func(t *testing.T) {
		f, err := os.CreateTemp("", "cpu-stat-*.txt")
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(f.Name())

		_, _ = f.WriteString("cpu  100 20 300 5000 10 0 0 0 0 0\n")
		f.Close()

		cpu, err := readCPUStat(f.Name())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cpu.user != 100 || cpu.nice != 20 || cpu.system != 300 || cpu.idle != 5000 || cpu.iowait != 10 {
			t.Errorf("wrong values: %+v", cpu)
		}
	})

	t.Run("cpu line not found", func(t *testing.T) {
		f, err := os.CreateTemp("", "cpu-stat-*.txt")
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(f.Name())

		_, _ = f.WriteString("cpu0 100 0 0 0 0\nintr 123 0\n")
		f.Close()

		_, err = readCPUStat(f.Name())
		if err == nil {
			t.Fatal("expected error for missing cpu line")
		}
	})
}

func TestReadLoadAvg(t *testing.T) {
	f, err := os.CreateTemp("", "loadavg-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())

	_, _ = f.WriteString("1.23 4.56 7.89 3/456 12345\n")
	f.Close()

	l1, l5, l15, err := readLoadAvg(f.Name())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if l1 != 1.23 || l5 != 4.56 || l15 != 7.89 {
		t.Errorf("got %.2f %.2f %.2f, want 1.23 4.56 7.89", l1, l5, l15)
	}
}

func TestReadMemInfo(t *testing.T) {
	f, err := os.CreateTemp("", "meminfo-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())

	_, _ = f.WriteString("MemTotal:       16384000 kB\n")
	_, _ = f.WriteString("MemFree:         2048000 kB\n")
	_, _ = f.WriteString("MemAvailable:   12288000 kB\n")
	_, _ = f.WriteString("Buffers:           1024 kB\n")
	f.Close()

	total, free, avail, err := readMemInfo(f.Name())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantTotal := int64(16384000) * 1024
	wantFree := int64(2048000) * 1024
	wantAvail := int64(12288000) * 1024
	if total != wantTotal {
		t.Errorf("total: got %d, want %d", total, wantTotal)
	}
	if free != wantFree {
		t.Errorf("free: got %d, want %d", free, wantFree)
	}
	if avail != wantAvail {
		t.Errorf("avail: got %d, want %d", avail, wantAvail)
	}
}
