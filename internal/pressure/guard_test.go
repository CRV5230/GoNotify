package pressure

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalGuardRateLimitAndReserve(t *testing.T) {
	guard := NewLocalGuard()
	ctx := context.Background()
	first, err := guard.Allow(ctx, "ingress:app", 1, time.Minute)
	if err != nil || !first.Allowed {
		t.Fatalf("expected first request allowed, decision=%#v err=%v", first, err)
	}
	second, err := guard.Allow(ctx, "ingress:app", 1, time.Minute)
	if err != nil {
		t.Fatalf("Allow() error = %v", err)
	}
	if second.Allowed || second.Reason != "rate_limited" {
		t.Fatalf("expected second request rate limited, got %#v", second)
	}
	reserved, err := guard.Reserve(ctx, "dedupe:app:key", time.Minute)
	if err != nil || !reserved {
		t.Fatalf("expected first reservation success, reserved=%t err=%v", reserved, err)
	}
	duplicate, err := guard.Reserve(ctx, "dedupe:app:key", time.Minute)
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	if duplicate {
		t.Fatal("expected duplicate reservation rejected")
	}
}

func TestLocalGuardAcquireReleasesConcurrencySlot(t *testing.T) {
	guard := NewLocalGuard()
	ctx := context.Background()
	release, decision, err := guard.Acquire(ctx, "target:example.com", 1, time.Minute)
	if err != nil || !decision.Allowed {
		t.Fatalf("expected first acquire allowed, decision=%#v err=%v", decision, err)
	}
	_, blocked, err := guard.Acquire(ctx, "target:example.com", 1, time.Minute)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if blocked.Allowed || blocked.Reason != "concurrency_limited" {
		t.Fatalf("expected blocked acquire, got %#v", blocked)
	}
	if err := release(ctx); err != nil {
		t.Fatalf("release error = %v", err)
	}
	_, allowed, err := guard.Acquire(ctx, "target:example.com", 1, time.Minute)
	if err != nil || !allowed.Allowed {
		t.Fatalf("expected acquire after release allowed, decision=%#v err=%v", allowed, err)
	}
}

func TestLocalGuardPrunesExpiredCountersAndReservations(t *testing.T) {
	guard := NewLocalGuard()
	now := time.Date(2026, 5, 16, 15, 0, 0, 0, time.UTC)
	guard.now = func() time.Time { return now }
	ctx := context.Background()
	if _, err := guard.Allow(ctx, "ingress:expired", 10, time.Second); err != nil {
		t.Fatalf("Allow() error = %v", err)
	}
	if reserved, err := guard.Reserve(ctx, "dedupe:expired", time.Second); err != nil || !reserved {
		t.Fatalf("Reserve() reserved=%t err=%v", reserved, err)
	}
	now = now.Add(2 * time.Second)
	if _, err := guard.Allow(ctx, "ingress:fresh", 10, time.Second); err != nil {
		t.Fatalf("Allow fresh error = %v", err)
	}
	diag := guard.Diagnostics()
	if diag["counter_keys"] != 1 || diag["reserved_keys"] != 0 {
		t.Fatalf("expected expired local guard keys pruned, diagnostics=%#v", diag)
	}
}

func TestRedisGuardUsesRedisProtocolForRuntimeAcceleration(t *testing.T) {
	addr, stop := startFakeRedis(t)
	defer stop()
	guard := NewRedisGuard(RedisConfig{Addr: addr, Timeout: time.Second, Prefix: "test"})
	ctx := context.Background()
	if err := guard.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
	reserved, err := guard.Reserve(ctx, "app:order-1", time.Minute)
	if err != nil || !reserved {
		t.Fatalf("expected first reserve success, reserved=%t err=%v", reserved, err)
	}
	duplicate, err := guard.Reserve(ctx, "app:order-1", time.Minute)
	if err != nil {
		t.Fatalf("Reserve duplicate error = %v", err)
	}
	if duplicate {
		t.Fatal("expected duplicate reserve to be suppressed")
	}
	allowed, err := guard.Allow(ctx, "ingress:app", 1, time.Minute)
	if err != nil || !allowed.Allowed {
		t.Fatalf("expected first allow success, decision=%#v err=%v", allowed, err)
	}
	blocked, err := guard.Allow(ctx, "ingress:app", 1, time.Minute)
	if err != nil {
		t.Fatalf("Allow blocked error = %v", err)
	}
	if blocked.Allowed {
		t.Fatalf("expected second allow blocked, got %#v", blocked)
	}
	release, acquired, err := guard.Acquire(ctx, "target:example.com", 1, time.Minute)
	if err != nil || !acquired.Allowed {
		t.Fatalf("expected first acquire success, decision=%#v err=%v", acquired, err)
	}
	_, overLimit, err := guard.Acquire(ctx, "target:example.com", 1, time.Minute)
	if err != nil {
		t.Fatalf("Acquire over limit error = %v", err)
	}
	if overLimit.Allowed {
		t.Fatalf("expected over-limit acquire blocked, got %#v", overLimit)
	}
	if err := release(ctx); err != nil {
		t.Fatalf("release error = %v", err)
	}
}

func TestRedisGuardReleaseIsIdempotentUnderConcurrency(t *testing.T) {
	addr, stop := startFakeRedis(t)
	defer stop()
	guard := NewRedisGuard(RedisConfig{Addr: addr, Timeout: time.Second, Prefix: "test"})
	ctx := context.Background()
	release, acquired, err := guard.Acquire(ctx, "target:race", 1, time.Minute)
	if err != nil || !acquired.Allowed {
		t.Fatalf("expected acquire success, decision=%#v err=%v", acquired, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = release(ctx)
		}()
	}
	wg.Wait()
}

func TestRedisGuardUsesAtomicEvalForRateAndLeaseTTL(t *testing.T) {
	addr, state, stop := startFakeRedisWithState(t)
	defer stop()
	guard := NewRedisGuard(RedisConfig{Addr: addr, Timeout: time.Second, Prefix: "test"})
	ctx := context.Background()
	if _, err := guard.Allow(ctx, "ingress:atomic", 2, time.Minute); err != nil {
		t.Fatalf("Allow() error = %v", err)
	}
	release, decision, err := guard.Acquire(ctx, "target:atomic", 2, time.Minute)
	if err != nil || !decision.Allowed {
		t.Fatalf("Acquire() decision=%#v err=%v", decision, err)
	}
	_ = release(ctx)
	if state.countCommand("EVAL") < 2 {
		t.Fatalf("expected rate and lease operations to use atomic EVAL, commands=%#v", state.commandsSnapshot())
	}
}

func startFakeRedis(t *testing.T) (string, func()) {
	addr, _, stop := startFakeRedisWithState(t)
	return addr, stop
}

func startFakeRedisWithState(t *testing.T) (string, *fakeRedisState, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake redis: %v", err)
	}
	state := &fakeRedisState{values: make(map[string]int), reserved: make(map[string]bool)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go state.serve(conn)
		}
	}()
	return ln.Addr().String(), state, func() {
		_ = ln.Close()
		<-done
	}
}

type fakeRedisState struct {
	mu       sync.Mutex
	values   map[string]int
	reserved map[string]bool
	commands []string
}

func (s *fakeRedisState) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		args, err := readFakeRedisCommand(reader)
		if err != nil {
			return
		}
		if len(args) == 0 {
			writeFakeRedisError(conn, "empty command")
			continue
		}
		s.handle(conn, args)
	}
}

func (s *fakeRedisState) handle(conn net.Conn, args []string) {
	cmd := strings.ToUpper(args[0])
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commands = append(s.commands, cmd)
	switch cmd {
	case "PING":
		writeFakeRedisSimple(conn, "PONG")
	case "EVAL":
		key := args[3]
		limit, _ := strconv.Atoi(args[4])
		s.values[key]++
		count := s.values[key]
		if count > limit && strings.Contains(args[1], "DECR") {
			s.values[key]--
		}
		writeFakeRedisInt(conn, count)
	case "SET":
		key := args[1]
		if s.reserved[key] {
			writeFakeRedisNull(conn)
			return
		}
		s.reserved[key] = true
		writeFakeRedisSimple(conn, "OK")
	case "INCR":
		key := args[1]
		s.values[key]++
		writeFakeRedisInt(conn, s.values[key])
	case "DECR":
		key := args[1]
		s.values[key]--
		writeFakeRedisInt(conn, s.values[key])
	case "PEXPIRE":
		writeFakeRedisInt(conn, 1)
	default:
		writeFakeRedisError(conn, "unsupported command")
	}
}

func (s *fakeRedisState) countCommand(command string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, seen := range s.commands {
		if seen == command {
			count++
		}
	}
	return count
}

func (s *fakeRedisState) commandsSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.commands))
	copy(out, s.commands)
	return out
}

func readFakeRedisCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("expected array")
	}
	count, err := strconv.Atoi(strings.TrimPrefix(line, "*"))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for i := 0; i < count; i++ {
		bulk, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(bulk), "$"))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func writeFakeRedisSimple(conn net.Conn, value string) { _, _ = fmt.Fprintf(conn, "+%s\r\n", value) }
func writeFakeRedisInt(conn net.Conn, value int)       { _, _ = fmt.Fprintf(conn, ":%d\r\n", value) }
func writeFakeRedisNull(conn net.Conn)                 { _, _ = fmt.Fprint(conn, "$-1\r\n") }
func writeFakeRedisError(conn net.Conn, value string)  { _, _ = fmt.Fprintf(conn, "-%s\r\n", value) }
