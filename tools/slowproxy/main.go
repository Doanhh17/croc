// Command slowproxy simulates one network link in front of one or more relays.
//
// Every connection that goes through one slowproxy process shares the same
// bandwidth, like a real internet connection: two relays behind the same
// slowproxy are "on the same network" (they share one bottleneck), two relays
// behind two different slowproxy processes are "on different networks".
// The limit applies separately to each direction (a full-duplex link).
//
// Example: one link of 10 Mbit/s in front of relay-a (control port 9009 and
// data ports 9010-9013 are forwarded, 5 consecutive ports):
//
//	slowproxy -route 9009=relay-a:9009 -ports 5 -rate 10Mbit
//
// Two relays behind the same 10 Mbit/s link:
//
//	slowproxy -route 9009=relay-a:9009,9109=relay-b:9009 -ports 5 -rate 10Mbit
//
// A croc relay tells clients its data ports (9010-9013), so a link must listen
// on the same port numbers as the relay behind it: give each link its own
// address (its own container in Docker, or -host 127.0.0.2 etc. on Linux).
//
// It runs anywhere Go runs (tc/netem is Linux only and needs root).
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// link is a shared token bucket: callers wait until the link has had time to
// carry their bytes at the configured rate.
type link struct {
	mu   sync.Mutex
	rate float64 // bytes per second, 0 = unlimited
	next time.Time
}

func (l *link) wait(n int) {
	if l.rate <= 0 || n <= 0 {
		return
	}
	l.mu.Lock()
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	l.next = l.next.Add(time.Duration(float64(n) / l.rate * float64(time.Second)))
	until := l.next
	l.mu.Unlock()
	time.Sleep(time.Until(until))
}

type route struct {
	listenPort int
	host       string
	targetPort int
}

func main() {
	routes := flag.String("route", "9009=127.0.0.1:9109", "comma separated LISTENPORT=HOST:PORT; each route forwards -ports consecutive ports")
	ports := flag.Int("ports", 5, "number of consecutive ports per route (croc relay: 1 control + 4 data)")
	rate := flag.String("rate", "10Mbit", "link speed per direction, e.g. 10Mbit, 500Kbit, 2MB, 0 = unlimited")
	listenHost := flag.String("host", "0.0.0.0", "address to listen on")
	flag.Parse()

	bytesPerSec, err := parseRate(*rate)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	rs, err := parseRoutes(*routes)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	up := &link{rate: bytesPerSec}   // client -> relay
	down := &link{rate: bytesPerSec} // relay -> client

	for _, r := range rs {
		for i := 0; i < *ports; i++ {
			in := net.JoinHostPort(*listenHost, strconv.Itoa(r.listenPort+i))
			out := net.JoinHostPort(r.host, strconv.Itoa(r.targetPort+i))
			l, err := net.Listen("tcp", in)
			if err != nil {
				log.Fatal(err)
			}
			log.Printf("link %s -> %s (%s per direction, shared)", in, out, *rate)
			go serve(l, out, up, down)
		}
	}
	select {}
}

func serve(l net.Listener, target string, up, down *link) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			s, err := net.Dial("tcp", target)
			if err != nil {
				log.Printf("cannot reach %s: %v", target, err)
				c.Close()
				return
			}
			go func() { throttledCopy(s, c, up); s.Close(); c.Close() }()
			throttledCopy(c, s, down)
			s.Close()
			c.Close()
		}()
	}
}

// throttledCopy copies src to dst, waiting on the shared link for every block.
func throttledCopy(dst io.Writer, src io.Reader, l *link) {
	buf := make([]byte, 16*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			l.wait(n)
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func parseRoutes(s string) ([]route, error) {
	var out []route
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		lp, target, ok := strings.Cut(item, "=")
		if !ok {
			return nil, fmt.Errorf("bad route %q, want LISTENPORT=HOST:PORT", item)
		}
		listen, err := strconv.Atoi(lp)
		if err != nil {
			return nil, fmt.Errorf("bad listen port in %q", item)
		}
		host, tp, err := net.SplitHostPort(target)
		if err != nil {
			return nil, fmt.Errorf("bad target in %q: %v", item, err)
		}
		tport, err := strconv.Atoi(tp)
		if err != nil {
			return nil, fmt.Errorf("bad target port in %q", item)
		}
		out = append(out, route{listen, host, tport})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no routes given")
	}
	return out, nil
}

// parseRate accepts Mbit, Kbit, MB, KB (decimal units) or plain bytes/second.
func parseRate(s string) (float64, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	units := []struct {
		suffix string
		mult   float64
	}{{"mbit", 1e6 / 8}, {"kbit", 1e3 / 8}, {"mb", 1e6}, {"kb", 1e3}}
	mult := 1.0
	for _, u := range units {
		if strings.HasSuffix(t, u.suffix) {
			mult, t = u.mult, strings.TrimSuffix(t, u.suffix)
			break
		}
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("bad -rate %q (examples: 10Mbit, 500Kbit, 2MB, 0)", s)
	}
	return v * mult, nil
}
