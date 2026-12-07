package multirelay

import (
	"sort"
	"sync"
	"testing"
	"time"
)

const mb = 1000 * 1000

// tryNext is a non-blocking Next, so tests can run in virtual time.
func (l *Lane) tryNext() (Chunk, status) {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	return l.s.nextLocked(l)
}

type simLane struct {
	rate   float64       // bytes per second
	joinAt time.Duration // when the lane appears
	dieAt  time.Duration // 0 = never
	lane   *Lane
	cur    *Chunk
	start  time.Duration
	free   time.Duration
	added  bool
	dead   bool
	done   bool
}

// simulate runs the scheduler against lanes of fixed speed in virtual time and
// returns when the last byte was delivered and which chunks were delivered.
func simulate(s *Scheduler, lanes []*simLane) (time.Duration, []Chunk) {
	var delivered []Chunk
	var now, end time.Duration
	poll := func(sl *simLane) {
		if !sl.added || sl.dead || sl.done || sl.cur != nil {
			return
		}
		c, st := sl.lane.tryNext()
		switch st {
		case got:
			sl.cur = &c
			sl.start = now
			sl.free = now + time.Duration(float64(c.Length)/sl.rate*float64(time.Second))
		case finished:
			sl.done = true
		}
	}
	join := func() {
		for i, sl := range lanes {
			if !sl.added && sl.joinAt <= now {
				sl.lane = s.AddLane("relay-" + string(rune('A'+i)))
				sl.added = true
			}
		}
		for _, sl := range lanes {
			poll(sl)
		}
	}
	join()
	for {
		var next *simLane
		for _, sl := range lanes {
			if sl.cur != nil && (next == nil || sl.free < next.free) {
				next = sl
			}
		}
		if next == nil {
			return end, delivered
		}
		now = next.free
		c := *next.cur
		next.cur = nil
		if next.dieAt > 0 && now >= next.dieAt {
			next.lane.Fail(c)
			next.dead = true
		} else {
			next.lane.Done(c, now-next.start)
			delivered = append(delivered, c)
			end = now
		}
		join()
	}
}

func assertCovers(t *testing.T, got []Chunk, want func(off int64) bool, size int64, block int64) {
	t.Helper()
	sort.Slice(got, func(i, j int) bool { return got[i].Offset < got[j].Offset })
	pos := int64(0)
	for _, c := range got {
		for pos < c.Offset {
			if want(pos) {
				t.Fatalf("block at %d was never sent", pos)
			}
			pos += block
		}
		if c.Offset != pos {
			t.Fatalf("chunk at %d overlaps or is misaligned (expected %d)", c.Offset, pos)
		}
		if c.Offset%block != 0 {
			t.Fatalf("chunk offset %d is not block aligned", c.Offset)
		}
		for off := c.Offset; off < c.Offset+int64(c.Length); off += block {
			if !want(off) {
				t.Fatalf("unwanted block %d was sent", off)
			}
		}
		pos += int64(c.Length)
		if rem := pos % block; rem != 0 && pos < size {
			t.Fatalf("chunk ending at %d is not block aligned and not the last", pos)
		}
	}
	for pos < size {
		if want(pos) {
			t.Fatalf("block at %d was never sent", pos)
		}
		pos += block
	}
}

func all(int64) bool { return true }

func TestEveryByteSentExactlyOnce(t *testing.T) {
	size := int64(200 * mb)
	s := New(Config{FileSize: size})
	lanes := []*simLane{{rate: 10 * mb}, {rate: 4 * mb}, {rate: 1 * mb}}
	_, got := simulate(s, lanes)
	assertCovers(t, got, all, size, DefaultBlockSize)
}

func TestFasterLanesCarryMoreAndFinishSooner(t *testing.T) {
	size := int64(300 * mb)
	rates := []float64{10 * mb, 4 * mb, 1 * mb}
	s := New(Config{FileSize: size})
	lanes := []*simLane{{rate: rates[0]}, {rate: rates[1]}, {rate: rates[2]}}
	finish, _ := simulate(s, lanes)

	// Stock croc: file is split evenly, the slowest lane decides the end.
	static := time.Duration(float64(size) / 3 / rates[2] * float64(time.Second))
	if finish > static/2 {
		t.Fatalf("adaptive took %v, static would take %v: expected under half", finish, static)
	}
	ideal := time.Duration(float64(size) / (rates[0] + rates[1] + rates[2]) * float64(time.Second))
	if finish > ideal*12/10 {
		t.Fatalf("adaptive took %v, ideal is %v: expected within 20%%", finish, ideal)
	}
	stats := s.Report()
	if stats[0].Bytes < 5*stats[2].Bytes {
		t.Fatalf("fast relay carried %d, slow relay %d: expected at least 5x", stats[0].Bytes, stats[2].Bytes)
	}
}

func TestChunkSizeFollowsLaneSpeed(t *testing.T) {
	s := New(Config{FileSize: 1000 * mb})
	fast, slow := s.AddLane("fast"), s.AddLane("slow")
	var fastSize, slowSize int
	for i := 0; i < 12; i++ {
		c, _ := fast.tryNext()
		fast.Done(c, time.Duration(float64(c.Length)/(20*mb)*float64(time.Second)))
		fastSize = c.Length
		c, _ = slow.tryNext()
		slow.Done(c, time.Duration(float64(c.Length)/(0.2*mb)*float64(time.Second)))
		slowSize = c.Length
	}
	if fastSize <= 10*slowSize {
		t.Fatalf("fast chunk %d should dwarf slow chunk %d", fastSize, slowSize)
	}
	for _, n := range []int{fastSize, slowSize} {
		if int64(n)%DefaultBlockSize != 0 || int64(n) < DefaultBlockSize || int64(n) > 4*1024*1024 {
			t.Fatalf("chunk size %d violates block/min/max rules", n)
		}
	}
}

func TestChunksShrinkNearTheEnd(t *testing.T) {
	size := int64(64 * mb)
	s := New(Config{FileSize: size})
	l := s.AddLane("a")
	s.AddLane("b")
	var last Chunk
	for {
		c, st := l.tryNext()
		if st != got {
			break
		}
		l.Done(c, time.Millisecond) // pretend the link is extremely fast
		if c.Offset+int64(c.Length) < size {
			last = c
		}
	}
	if int64(last.Length) > 4*DefaultBlockSize {
		t.Fatalf("chunk near the end is still %d bytes", last.Length)
	}
}

func TestRelayDiesMidTransfer(t *testing.T) {
	size := int64(120 * mb)
	s := New(Config{FileSize: size})
	lanes := []*simLane{{rate: 8 * mb}, {rate: 8 * mb, dieAt: 3 * time.Second}}
	_, got := simulate(s, lanes)
	assertCovers(t, got, all, size, DefaultBlockSize)
	if err := s.Err(); err != nil {
		t.Fatalf("a surviving lane exists but Err = %v", err)
	}
	stats := s.Report()
	if !stats[1].Failed || stats[0].Failed {
		t.Fatalf("expected relay B failed and A alive, got %+v", stats)
	}
}

func TestAllLanesFailIsAnError(t *testing.T) {
	s := New(Config{FileSize: 10 * mb})
	a, b := s.AddLane("a"), s.AddLane("b")
	ca, _ := a.tryNext()
	cb, _ := b.tryNext()
	a.Fail(ca)
	b.Fail(cb)
	if s.Err() == nil {
		t.Fatal("expected an error when every lane failed with data left")
	}
	c := s.AddLane("replacement")
	if s.Err() != nil {
		t.Fatal("a new lane should make the transfer viable again")
	}
	if _, st := c.tryNext(); st != got {
		t.Fatal("replacement lane should receive the failed chunks")
	}
}

func TestRelayAddedMidTransfer(t *testing.T) {
	size := int64(240 * mb)
	alone := New(Config{FileSize: size})
	aloneEnd, _ := simulate(alone, []*simLane{{rate: 8 * mb}})

	s := New(Config{FileSize: size})
	lanes := []*simLane{{rate: 8 * mb}, {rate: 8 * mb, joinAt: 5 * time.Second}}
	end, got := simulate(s, lanes)
	assertCovers(t, got, all, size, DefaultBlockSize)
	if end > aloneEnd*7/10 {
		t.Fatalf("joining a second relay should cut the time well below %v, got %v", aloneEnd, end)
	}
	if st := s.Report(); len(st) != 2 || st[1].Bytes == 0 {
		t.Fatalf("late relay carried nothing: %+v", st)
	}
}

func TestResumeSkipsBlocksTheReceiverHas(t *testing.T) {
	size := int64(80 * mb)
	block := DefaultBlockSize
	// The receiver already has every third block.
	want := func(off int64) bool { return (off/block)%3 != 0 }
	s := New(Config{FileSize: size, Wanted: want})
	_, got := simulate(s, []*simLane{{rate: 5 * mb}, {rate: 2 * mb}})
	assertCovers(t, got, want, size, block)
}

func TestLastChunkMayBeShort(t *testing.T) {
	size := int64(5*DefaultBlockSize + 123)
	s := New(Config{FileSize: size})
	_, got := simulate(s, []*simLane{{rate: mb}})
	assertCovers(t, got, all, size, DefaultBlockSize)
}

func TestEmptyFile(t *testing.T) {
	s := New(Config{FileSize: 0})
	l := s.AddLane("a")
	if _, ok := l.Next(); ok {
		t.Fatal("an empty file has no chunks")
	}
}

// Real goroutines and real blocking, to check Next/Done/Fail under concurrency.
func TestConcurrentLanes(t *testing.T) {
	size := int64(8 * 1024 * 1024)
	s := New(Config{FileSize: size, TargetTime: 5 * time.Millisecond})
	rates := []float64{64 * 1024 * 1024, 32 * 1024 * 1024, 4 * 1024 * 1024}
	var mu sync.Mutex
	var got []Chunk
	var wg sync.WaitGroup
	for i, r := range rates {
		lane := s.AddLane(string(rune('A' + i)))
		wg.Add(1)
		go func(l *Lane, rate float64) {
			defer wg.Done()
			for {
				c, ok := l.Next()
				if !ok {
					return
				}
				d := time.Duration(float64(c.Length) / rate * float64(time.Second))
				time.Sleep(d)
				l.Done(c, d)
				mu.Lock()
				got = append(got, c)
				mu.Unlock()
			}
		}(lane, r)
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("lanes did not finish: deadlock")
	}
	assertCovers(t, got, all, size, DefaultBlockSize)
}

func TestFailedChunkIsResentWhileOthersWait(t *testing.T) {
	// Lane B holds the last chunk while lane A is idle and waiting in Next.
	// B fails: A must wake up and receive the chunk.
	s := New(Config{FileSize: DefaultBlockSize})
	a, b := s.AddLane("a"), s.AddLane("b")
	cb, ok := b.Next()
	if !ok {
		t.Fatal("b should get the only chunk")
	}
	result := make(chan Chunk, 1)
	go func() {
		c, ok := a.Next()
		if ok {
			result <- c
		} else {
			close(result)
		}
	}()
	time.Sleep(50 * time.Millisecond)
	b.Fail(cb)
	select {
	case c, ok := <-result:
		if !ok || c != cb {
			t.Fatalf("a got %+v ok=%v, want %+v", c, ok, cb)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a was never woken up")
	}
}

func TestStopReleasesWaitingLanes(t *testing.T) {
	s := New(Config{FileSize: DefaultBlockSize})
	a, b := s.AddLane("a"), s.AddLane("b")
	if _, ok := b.Next(); !ok {
		t.Fatal("b should get the chunk")
	}
	released := make(chan bool, 1)
	go func() { _, ok := a.Next(); released <- ok }()
	time.Sleep(50 * time.Millisecond)
	s.Stop()
	select {
	case ok := <-released:
		if ok {
			t.Fatal("Next must return false after Stop")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not release the waiting lane")
	}
}

func TestBuildEndpoints(t *testing.T) {
	// croc relays announce their data ports; the first port (9009) is control only.
	ports := []string{"9010", "9011", "9012", "9013"}

	t.Run("single relay matches stock croc", func(t *testing.T) {
		eps, err := BuildEndpoints("relay.example.com:9009", nil, ports)
		if err != nil || len(eps) != 4 || eps[0].Address != "relay.example.com:9010" || eps[3].Address != "relay.example.com:9013" {
			t.Fatalf("got %+v, %v", eps, err)
		}
		if eps[0].Relay != "relay.example.com:9009" {
			t.Fatalf("relay label should be the control address, got %q", eps[0].Relay)
		}
	})
	t.Run("two relays with default layout", func(t *testing.T) {
		eps, err := BuildEndpoints("a.example.com:9009", []string{"b.example.com"}, ports)
		if err != nil || len(eps) != 8 {
			t.Fatalf("got %+v, %v", eps, err)
		}
		if eps[4].Address != "b.example.com:9010" || eps[7].Address != "b.example.com:9013" || eps[4].Relay != "b.example.com:9009" {
			t.Fatalf("unexpected extra lanes: %+v", eps[4:])
		}
	})
	t.Run("any number of relays, ports shifted", func(t *testing.T) {
		extras := []string{"127.0.0.1:9109", "10.0.0.7", "[::1]:9209", "10.0.0.8:9309"}
		eps, err := BuildEndpoints("127.0.0.1:9009", extras, ports)
		if err != nil || len(eps) != 20 {
			t.Fatalf("got %d endpoints, %v", len(eps), err)
		}
		if eps[4].Address != "127.0.0.1:9110" || eps[7].Address != "127.0.0.1:9113" {
			t.Fatalf("shifted ports wrong: %+v", eps[4:8])
		}
		if eps[12].Address != "[::1]:9210" {
			t.Fatalf("ipv6 relay wrong: %+v", eps[12])
		}
		relays := map[string]int{}
		for _, e := range eps {
			relays[e.Relay]++
		}
		if len(relays) != 5 {
			t.Fatalf("expected 5 distinct relays, got %v", relays)
		}
	})
	t.Run("primary listed again is ignored", func(t *testing.T) {
		eps, _ := BuildEndpoints("a:9009", []string{"a:9009", "b:9009"}, ports)
		if len(eps) != 8 {
			t.Fatalf("got %d lanes, want 8", len(eps))
		}
	})
	t.Run("no port on the primary means the default", func(t *testing.T) {
		eps, err := BuildEndpoints("127.0.0.1", []string{"127.0.0.1:9109"}, ports)
		if err != nil || eps[4].Address != "127.0.0.1:9110" {
			t.Fatalf("got %+v, %v", eps, err)
		}
	})
	t.Run("bad port is an error", func(t *testing.T) {
		if _, err := BuildEndpoints("a:9009", []string{"b:http"}, ports); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("sender and receiver agree on lane order", func(t *testing.T) {
		x, _ := BuildEndpoints("a:9009", []string{"b", "c"}, ports)
		y, _ := BuildEndpoints("a", []string{"b:9009", "c:9009"}, ports)
		for i := range x {
			if x[i] != y[i] {
				t.Fatalf("lane %d differs: %+v vs %+v", i, x[i], y[i])
			}
		}
	})
}

func TestParseList(t *testing.T) {
	got := ParseList(" a:1, b ,,a:1,c ")
	if len(got) != 3 || got[0] != "a:1" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("got %v", got)
	}
}

// With a window, a lane can only have that many chunks waiting for Done.
func TestWindowLimitsChunksInFlight(t *testing.T) {
	s := New(Config{FileSize: 100 * mb, Window: 2})
	l := s.AddLane("a")
	s.AddLane("b") // keeps the transfer alive so Next would otherwise keep giving
	c1, st1 := l.tryNext()
	c2, st2 := l.tryNext()
	_, st3 := l.tryNext()
	if st1 != got || st2 != got || st3 != wait {
		t.Fatalf("want got, got, wait; have %v %v %v", st1, st2, st3)
	}
	l.Done(c1, time.Millisecond)
	if _, st := l.tryNext(); st != got {
		t.Fatal("after one Done the lane should get work again")
	}
	l.Fail(c2)
	if !l.Failed() {
		t.Fatal("lane should be failed")
	}
}

// Acknowledged delivery with a window: a slow lane keeps only a small share,
// so the transfer finishes close to the ideal time even with a 10x slower relay.
func TestWindowKeepsSlowLaneFromHoardingTheTail(t *testing.T) {
	size := int64(100 * mb)
	s := New(Config{FileSize: size, Window: 2})
	end, got := simulate(s, []*simLane{{rate: 5 * mb}, {rate: 0.5 * mb}})
	assertCovers(t, got, all, size, DefaultBlockSize)
	ideal := time.Duration(float64(size) / (5.5 * mb) * float64(time.Second))
	if end > ideal*11/10 {
		t.Fatalf("took %v, ideal %v", end, ideal)
	}
	if st := s.Report(); st[1].Bytes*100/size > 12 {
		t.Fatalf("slow lane carried %d%%, expected about 9%%", st[1].Bytes*100/size)
	}
}
