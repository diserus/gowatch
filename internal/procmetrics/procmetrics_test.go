package procmetrics

import (
	"testing"
)

func TestParseStat(t *testing.T) {
	line := "12345 (myapp) R 1 12345 12345 0 -1 0 0 0 0 0 500 600 0 0 0 0 0 0 4192832 104857600 4 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0"

	st, err := parseStat(line)
	if err != nil {
		t.Fatalf("parseStat() error = %v", err)
	}
	if st.utime != 500 {
		t.Errorf("utime = %d, want 500", st.utime)
	}
	if st.stime != 600 {
		t.Errorf("stime = %d, want 600", st.stime)
	}
	if st.threads != 0 {
		t.Errorf("threads = %d, want 0", st.threads)
	}
	if st.rss != 4 {
		t.Errorf("rss = %d, want 4", st.rss)
	}
	if st.vsize != 104857600 {
		t.Errorf("vsize = %d, want 104857600", st.vsize)
	}
}
