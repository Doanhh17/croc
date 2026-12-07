// Command relaybench measures croc transfers through one or more relays.
//
// For each scenario it creates a random file, runs `croc send` and `croc`
// (receive) as two separate processes, times the transfer, checks that the
// received file is byte-for-byte identical (SHA-256) and prints how much each
// relay carried. It is what the Docker demo runs, but it also works on its
// own on Windows, macOS or Linux.
//
//	relaybench -croc ./croc -size 30 \
//	  -scenario "1 relay|link-a:9009|" \
//	  -scenario "2 relay khac mang|link-a:9009|link-b:9009" \
//	  -scenario "2 relay cung mang|link-shared:9009|link-shared:9109"
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type scenario struct {
	name, relay, relays string
}

type scenarios []scenario

func (s *scenarios) String() string { return fmt.Sprint(*s) }
func (s *scenarios) Set(v string) error {
	parts := strings.Split(v, "|")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("scenario must be NAME|RELAY|EXTRA_RELAYS, got %q", v)
	}
	*s = append(*s, scenario{parts[0], parts[1], parts[2]})
	return nil
}

// syncBuffer is a bytes.Buffer safe for a process writing while we read.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type result struct {
	name    string
	seconds float64
	mbps    float64
	ok      bool
	err     error
	table   string
}

func main() {
	crocPath := flag.String("croc", "croc", "path to the croc binary")
	sizeMB := flag.Int("size", 30, "size of the test file in MB")
	waitFor := flag.String("wait", "", "comma separated host:port to wait for before starting")
	timeout := flag.Duration("timeout", 5*time.Minute, "time limit per scenario")
	var list scenarios
	flag.Var(&list, "scenario", "NAME|RELAY|EXTRA_RELAYS (repeatable; EXTRA_RELAYS may be empty)")
	flag.Parse()
	if len(list) == 0 {
		fmt.Fprintln(os.Stderr, "give at least one -scenario")
		os.Exit(2)
	}

	for _, addr := range strings.Split(*waitFor, ",") {
		if addr = strings.TrimSpace(addr); addr != "" {
			waitTCP(addr, 60*time.Second)
		}
	}

	work, err := os.MkdirTemp("", "relaybench")
	check(err)
	defer os.RemoveAll(work)
	src := filepath.Join(work, "testfile.bin")
	sum := makeFile(src, int64(*sizeMB)*1000*1000)
	fmt.Printf("file: %d MB random data, sha256 %x\n\n", *sizeMB, sum[:8])

	var results []result
	for i, sc := range list {
		fmt.Printf("=== %s: --relay %s", sc.name, sc.relay)
		if sc.relays != "" {
			fmt.Printf(" --relays %s", sc.relays)
		}
		fmt.Println()
		r := run(*crocPath, sc, src, sum, filepath.Join(work, fmt.Sprintf("out%d", i)), *sizeMB, *timeout, i)
		if r.err != nil {
			fmt.Printf("    FAILED: %v\n\n", r.err)
		} else {
			fmt.Printf("    %.1f s, %.2f MB/s, file identical: %v\n", r.seconds, r.mbps, r.ok)
			if r.table != "" {
				fmt.Println(indent(r.table))
			}
			fmt.Println()
		}
		results = append(results, r)
	}

	fmt.Println("=== summary")
	fmt.Printf("%-28s %9s %10s %10s\n", "scenario", "time", "speed", "file ok")
	failed := false
	for _, r := range results {
		if r.err != nil {
			failed = true
			fmt.Printf("%-28s %9s %10s %10s\n", r.name, "-", "-", "ERROR")
			continue
		}
		if !r.ok {
			failed = true
		}
		fmt.Printf("%-28s %7.1f s %5.2f MB/s %10v\n", r.name, r.seconds, r.mbps, r.ok)
	}
	if failed {
		os.Exit(1)
	}
}

func run(crocPath string, sc scenario, src string, sum [32]byte, outDir string, sizeMB int, timeout time.Duration, n int) result {
	res := result{name: sc.name}
	check(os.MkdirAll(outDir, 0o755))
	secret := fmt.Sprintf("%d%03d-relaybench-%d", 1000+n, time.Now().UnixNano()%1000, time.Now().UnixNano()%100000)

	relayArgs := []string{"--relay", sc.relay}
	if sc.relays != "" {
		relayArgs = append(relayArgs, "--relays", sc.relays)
	}
	env := append(os.Environ(), "CROC_SECRET="+secret)

	var sendErr syncBuffer
	send := exec.Command(crocPath, append(relayArgs, "send", "--no-local", src)...)
	send.Env, send.Stderr, send.Stdout = env, &sendErr, &sendErr
	if err := send.Start(); err != nil {
		res.err = err
		return res
	}
	// wait for the sender to register with the relay
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(sendErr.String(), "Code is") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)

	var recvErr syncBuffer
	recv := exec.Command(crocPath, append(append([]string{"--yes", "--overwrite"}, relayArgs...), "--out", outDir)...)
	recv.Env, recv.Stderr, recv.Stdout = env, &recvErr, &recvErr
	start := time.Now()
	if err := recv.Start(); err != nil {
		send.Process.Kill()
		res.err = err
		return res
	}

	done := make(chan error, 2)
	go func() { done <- recv.Wait() }()
	go func() { done <- send.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil && res.err == nil {
				res.err = fmt.Errorf("croc exited with %v\n--- sender ---\n%s\n--- receiver ---\n%s", err, tail(sendErr.String()), tail(recvErr.String()))
			}
		case <-timer.C:
			send.Process.Kill()
			recv.Process.Kill()
			res.err = fmt.Errorf("timed out after %v\n--- sender ---\n%s\n--- receiver ---\n%s", timeout, tail(sendErr.String()), tail(recvErr.String()))
			return res
		}
	}
	res.seconds = time.Since(start).Seconds()
	if res.err != nil {
		return res
	}
	res.mbps = float64(sizeMB) / res.seconds

	got, err := fileSum(filepath.Join(outDir, filepath.Base(src)))
	if err != nil {
		res.err = err
		return res
	}
	res.ok = got == sum
	res.table = relayTable(sendErr.String())
	return res
}

// relayTable extracts the per-relay report croc prints at the end of a send.
func relayTable(out string) string {
	i := strings.LastIndex(out, "relay ")
	for i > 0 && out[i-1] != '\n' {
		i = strings.LastIndex(out[:i], "relay ")
	}
	if i < 0 {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(out[i:], "\n") {
		l = strings.TrimRight(strings.TrimSpace(strings.Split(l, "\r")[0]), " ")
		if l == "" {
			break
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n")
}

func makeFile(path string, size int64) [32]byte {
	f, err := os.Create(path)
	check(err)
	defer f.Close()
	h := sha256.New()
	_, err = io.CopyN(io.MultiWriter(f, h), rand.Reader, size)
	check(err)
	var s [32]byte
	copy(s[:], h.Sum(nil))
	return s
}

func fileSum(path string) ([32]byte, error) {
	var s [32]byte
	f, err := os.Open(path)
	if err != nil {
		return s, fmt.Errorf("received file missing: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return s, err
	}
	copy(s[:], h.Sum(nil))
	return s, nil
}

func waitTCP(addr string, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			c.Close()
			return
		}
		if time.Now().After(deadline) {
			fmt.Fprintf(os.Stderr, "%s not reachable: %v\n", addr, err)
			os.Exit(1)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func indent(s string) string { return "    " + strings.ReplaceAll(s, "\n", "\n    ") }

func tail(s string) string {
	if len(s) > 1500 {
		return "..." + s[len(s)-1500:]
	}
	return s
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
