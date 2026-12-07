package main

import (
	"bytes"
	"sync"
	"testing"
	"time"
)

func TestLinkHonoursLimit(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 200*1000)
	var out bytes.Buffer
	start := time.Now()
	throttledCopy(&out, bytes.NewReader(data), &link{rate: 1e6}) // 1 MB/s
	took := time.Since(start)
	if out.Len() != len(data) {
		t.Fatalf("copied %d of %d bytes", out.Len(), len(data))
	}
	if took < 150*time.Millisecond || took > 600*time.Millisecond {
		t.Fatalf("200 KB at 1 MB/s took %v, expected about 200ms", took)
	}
}

// Two copies through the SAME link share its bandwidth: together they take
// as long as one copy of twice the size.
func TestLinkIsShared(t *testing.T) {
	l := &link{rate: 1e6}
	data := bytes.Repeat([]byte("x"), 150*1000)
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out bytes.Buffer
			throttledCopy(&out, bytes.NewReader(data), l)
		}()
	}
	wg.Wait()
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Fatalf("2 x 150 KB over one 1 MB/s link took %v, expected about 300ms", took)
	}
}

func TestParseRate(t *testing.T) {
	for in, want := range map[string]float64{"10Mbit": 1.25e6, "500kbit": 62500, "1MB": 1e6, "500KB": 5e5, "0": 0, "2048": 2048} {
		if got, err := parseRate(in); err != nil || got != want {
			t.Fatalf("parseRate(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseRate("fast"); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseRoutes(t *testing.T) {
	rs, err := parseRoutes("9009=relay-a:9009, 9109=relay-b:9009")
	if err != nil || len(rs) != 2 || rs[1].listenPort != 9109 || rs[1].host != "relay-b" || rs[1].targetPort != 9009 {
		t.Fatalf("got %+v, %v", rs, err)
	}
	if _, err := parseRoutes("9009"); err == nil {
		t.Fatal("expected error")
	}
}
