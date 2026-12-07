package multirelay

import (
	"errors"
	"sync"
	"time"
)

// DefaultBlockSize is croc's unit of resume: the receiver tracks which
// 32 KiB blocks it already has. Every chunk starts on a block boundary and,
// except for the end of the file, is a whole number of blocks, so resume keeps
// working no matter how large the chunks become.
const DefaultBlockSize int64 = 32 * 1024

// Chunk is one contiguous piece of the file.
type Chunk struct {
	Offset int64
	Length int
}

// Config tunes the scheduler. Zero values are replaced by defaults.
type Config struct {
	// FileSize is the number of bytes to send.
	FileSize int64
	// BlockSize is the alignment of chunks (default 32 KiB).
	BlockSize int64
	// MinChunk and MaxChunk bound the chunk size (default 32 KiB and 4 MiB).
	// The receiver gives up on a message that takes more than 10 s to arrive,
	// so MaxChunk should stay small enough for the slowest expected link.
	MinChunk, MaxChunk int64
	// InitChunk is the size used before a lane has been measured (default 64 KiB).
	InitChunk int64
	// TargetTime is how long we would like one chunk to take on a lane.
	// A lane's chunk size is its measured speed multiplied by TargetTime.
	TargetTime time.Duration
	// Alpha is the weight of the newest speed sample, 0 < Alpha <= 1 (default 0.3).
	Alpha float64
	// Window is the most chunks a lane may have in flight (sent but not yet
	// confirmed with Done). Use it when Done is called on the receiver's
	// acknowledgement: a slow lane then never holds more than a little of
	// the file. 0 means no limit (Done is called right after sending).
	Window int
	// Wanted reports whether the receiver still needs the block at offset.
	// nil means every block is needed. It is used to skip blocks on resume.
	Wanted func(offset int64) bool
}

func (c *Config) setDefaults() {
	if c.BlockSize <= 0 {
		c.BlockSize = DefaultBlockSize
	}
	if c.MinChunk < c.BlockSize {
		c.MinChunk = c.BlockSize
	}
	if c.MaxChunk <= 0 {
		c.MaxChunk = 4 * 1024 * 1024
	}
	if c.MaxChunk < c.MinChunk {
		c.MaxChunk = c.MinChunk
	}
	if c.InitChunk <= 0 {
		c.InitChunk = 2 * c.BlockSize
	}
	if c.TargetTime <= 0 {
		c.TargetTime = 500 * time.Millisecond
	}
	if c.Alpha <= 0 || c.Alpha > 1 {
		c.Alpha = 0.3
	}
}

// Scheduler hands out chunks of one file to lanes (connections).
//
// It is a single shared queue: a lane that finishes a chunk immediately asks
// for the next one. Fast lanes therefore carry more of the file than slow
// ones without anyone having to know the speeds in advance. Each lane also
// receives chunks sized to its own measured speed.
//
// A Scheduler is safe for concurrent use. Create one per file.
type Scheduler struct {
	mu       sync.Mutex
	cond     *sync.Cond
	cfg      Config
	next     int64   // first byte never handed out
	retry    []Chunk // handed out before, but their lane died
	lanes    []*Lane
	inflight int // chunks handed out and not yet reported
	stopped  bool
	started  time.Time
}

// Lane is one data connection's view of the scheduler.
type Lane struct {
	s        *Scheduler
	relay    string
	rate     float64 // smoothed bytes per second, 0 until measured
	lastSize int64
	inflight int // chunks handed to this lane and not yet Done or Fail
	dead     bool
	bytes    int64
	chunks   int
	lastDone time.Time
}

// New creates a scheduler for a file.
func New(cfg Config) *Scheduler {
	cfg.setDefaults()
	s := &Scheduler{cfg: cfg, started: time.Now()}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// AddLane registers a connection that belongs to relay. It can be called at
// any time, including in the middle of a transfer: the new lane just starts
// asking for work, which is how a relay is added while a file is being sent.
func (s *Scheduler) AddLane(relay string) *Lane {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := &Lane{s: s, relay: relay}
	s.lanes = append(s.lanes, l)
	s.cond.Broadcast()
	return l
}

// Stop wakes every lane and makes Next return false. Use it on cancellation.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	s.stopped = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Err returns a non-nil error when part of the file can no longer be sent
// because every lane has failed.
func (s *Scheduler) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.aliveLocked() > 0 {
		return nil
	}
	if len(s.retry) > 0 || s.freshLeftLocked() {
		return errors.New("all relay connections failed before the file was fully sent")
	}
	return nil
}

type status int

const (
	got      status = iota // a chunk was returned
	wait                   // no work right now, but a lane may still give some back
	finished               // nothing left to do
)

// Next returns the next chunk for this lane, sized for its speed. It blocks
// while the remaining chunks are in flight on other lanes (one of them may
// fail and need to be resent) and returns false once the file is fully handed
// out and acknowledged, the lane is dead, or the scheduler was stopped.
func (l *Lane) Next() (Chunk, bool) {
	s := l.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		c, st := s.nextLocked(l)
		switch st {
		case got:
			return c, true
		case finished:
			return Chunk{}, false
		}
		s.cond.Wait()
	}
}

func (s *Scheduler) nextLocked(l *Lane) (Chunk, status) {
	if s.stopped || l.dead {
		return Chunk{}, finished
	}
	if s.cfg.Window > 0 && l.inflight >= s.cfg.Window {
		return Chunk{}, wait // this lane must hear back about earlier chunks first
	}
	c, ok := s.takeLocked(l)
	if ok {
		s.inflight++
		l.inflight++
		return c, got
	}
	if s.inflight == 0 {
		s.cond.Broadcast() // let other waiting lanes see that we are done
		return Chunk{}, finished
	}
	return Chunk{}, wait
}

// Failed reports whether the lane has been retired by Fail.
func (l *Lane) Failed() bool {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	return l.dead
}

// Done reports that chunk c arrived and took elapsed. The measurement updates
// this lane's speed estimate, so elapsed should measure delivery, ideally the
// time until the receiver acknowledged the chunk.
func (l *Lane) Done(c Chunk, elapsed time.Duration) {
	s := l.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if elapsed < time.Millisecond {
		elapsed = time.Millisecond
	}
	sample := float64(c.Length) / elapsed.Seconds()
	if l.rate == 0 {
		l.rate = sample
	} else {
		l.rate = s.cfg.Alpha*sample + (1-s.cfg.Alpha)*l.rate
	}
	l.bytes += int64(c.Length)
	l.chunks++
	l.lastDone = time.Now()
	l.inflight--
	s.inflight--
	s.cond.Broadcast()
}

// Fail reports that chunk c could not be sent. The lane is retired and the
// chunk goes back to the queue for the other lanes.
func (l *Lane) Fail(c Chunk) {
	s := l.s
	s.mu.Lock()
	defer s.mu.Unlock()
	l.dead = true
	s.retry = append(s.retry, c)
	l.inflight--
	s.inflight--
	s.cond.Broadcast()
}

// takeLocked picks the next chunk for l, or reports that there is none.
func (s *Scheduler) takeLocked(l *Lane) (Chunk, bool) {
	size := s.sizeForLocked(l)

	if len(s.retry) > 0 {
		c := s.retry[0]
		if int64(c.Length) > size {
			s.retry[0] = Chunk{Offset: c.Offset + size, Length: c.Length - int(size)}
			c = Chunk{Offset: c.Offset, Length: int(size)}
		} else {
			s.retry = s.retry[1:]
		}
		l.lastSize = int64(c.Length)
		return c, true
	}

	if !s.freshLeftLocked() {
		return Chunk{}, false
	}
	n := size
	if s.next+n > s.cfg.FileSize {
		n = s.cfg.FileSize - s.next
	}
	// A chunk must not swallow a block the receiver does not need.
	if w := s.cfg.Wanted; w != nil {
		for off := s.next + s.cfg.BlockSize; off < s.next+n; off += s.cfg.BlockSize {
			if !w(off) {
				n = off - s.next
				break
			}
		}
	}
	c := Chunk{Offset: s.next, Length: int(n)}
	s.next += n
	l.lastSize = n
	return c, true
}

// freshLeftLocked skips blocks nobody needs and reports whether any
// never-sent data remains.
func (s *Scheduler) freshLeftLocked() bool {
	if w := s.cfg.Wanted; w != nil {
		for s.next < s.cfg.FileSize && !w(s.next) {
			s.next += s.cfg.BlockSize
		}
	}
	return s.next < s.cfg.FileSize
}

// sizeForLocked decides how big the next chunk for l should be.
//
//   - An unmeasured lane starts small (InitChunk).
//   - A measured lane gets speed x TargetTime, so every chunk takes about the
//     same time whatever the link: big chunks on fast links, small on slow ones.
//   - Growth is limited to 2x per chunk so one lucky sample cannot overshoot.
//   - Near the end of the file chunks shrink to a fair share of what is left,
//     so the slowest lane is not stuck with a large final chunk.
func (s *Scheduler) sizeForLocked(l *Lane) int64 {
	cfg := s.cfg
	size := cfg.InitChunk
	if l.rate > 0 {
		size = int64(l.rate * cfg.TargetTime.Seconds())
		if l.lastSize > 0 && size > 2*l.lastSize {
			size = 2 * l.lastSize
		}
	}
	if size > cfg.MaxChunk {
		size = cfg.MaxChunk
	}
	if alive := int64(s.aliveLocked()); alive > 0 {
		if share := s.remainingLocked() / (2 * alive); size > share {
			size = share
		}
	}
	size = size / cfg.BlockSize * cfg.BlockSize
	if size < cfg.MinChunk {
		size = cfg.MinChunk
	}
	return size
}

func (s *Scheduler) remainingLocked() int64 {
	left := s.cfg.FileSize - s.next
	if left < 0 {
		left = 0
	}
	for _, c := range s.retry {
		left += int64(c.Length)
	}
	return left
}

func (s *Scheduler) aliveLocked() int {
	n := 0
	for _, l := range s.lanes {
		if !l.dead {
			n++
		}
	}
	return n
}
