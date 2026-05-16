package pressure

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Decision struct {
	Allowed   bool
	Reason    string
	Remaining int
}

type ReleaseFunc func(context.Context) error

type Guard interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (Decision, error)
	Reserve(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Acquire(ctx context.Context, key string, limit int, ttl time.Duration) (ReleaseFunc, Decision, error)
	Diagnostics() map[string]any
}

type NoopGuard struct{}

func (NoopGuard) Allow(context.Context, string, int, time.Duration) (Decision, error) {
	return Decision{Allowed: true, Remaining: -1}, nil
}

func (NoopGuard) Reserve(context.Context, string, time.Duration) (bool, error) { return true, nil }

func (NoopGuard) Acquire(context.Context, string, int, time.Duration) (ReleaseFunc, Decision, error) {
	return func(context.Context) error { return nil }, Decision{Allowed: true, Remaining: -1}, nil
}

func (NoopGuard) Diagnostics() map[string]any { return map[string]any{"kind": "noop"} }

type LocalGuard struct {
	mu       sync.Mutex
	counters map[string]counter
	leases   map[string]int
	reserved map[string]time.Time
	now      func() time.Time
}

type counter struct {
	value     int
	expiresAt time.Time
}

func NewLocalGuard() *LocalGuard {
	return &LocalGuard{
		counters: make(map[string]counter),
		leases:   make(map[string]int),
		reserved: make(map[string]time.Time),
		now:      time.Now,
	}
}

func (g *LocalGuard) Allow(_ context.Context, key string, limit int, window time.Duration) (Decision, error) {
	if limit <= 0 {
		return Decision{Allowed: true, Remaining: -1}, nil
	}
	if window <= 0 {
		window = time.Second
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.pruneExpiredLocked(now)
	item := g.counters[key]
	if item.expiresAt.IsZero() || !item.expiresAt.After(now) {
		item = counter{expiresAt: now.Add(window)}
	}
	item.value++
	g.counters[key] = item
	if item.value > limit {
		return Decision{Allowed: false, Reason: "rate_limited", Remaining: 0}, nil
	}
	return Decision{Allowed: true, Remaining: limit - item.value}, nil
}

func (g *LocalGuard) Reserve(_ context.Context, key string, ttl time.Duration) (bool, error) {
	if key == "" {
		return true, nil
	}
	if ttl <= 0 {
		ttl = time.Minute
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.pruneExpiredLocked(now)
	if expiresAt, ok := g.reserved[key]; ok && expiresAt.After(now) {
		return false, nil
	}
	g.reserved[key] = now.Add(ttl)
	return true, nil
}

func (g *LocalGuard) Acquire(_ context.Context, key string, limit int, ttl time.Duration) (ReleaseFunc, Decision, error) {
	if limit <= 0 {
		return func(context.Context) error { return nil }, Decision{Allowed: true, Remaining: -1}, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	current := g.leases[key]
	if current >= limit {
		return nil, Decision{Allowed: false, Reason: "concurrency_limited", Remaining: 0}, nil
	}
	g.leases[key] = current + 1
	released := false
	return func(context.Context) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		if released {
			return nil
		}
		released = true
		if g.leases[key] <= 1 {
			delete(g.leases, key)
		} else {
			g.leases[key]--
		}
		return nil
	}, Decision{Allowed: true, Remaining: limit - current - 1}, nil
}

func (g *LocalGuard) Diagnostics() map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneExpiredLocked(g.now())
	return map[string]any{"kind": "local", "active_lease_keys": len(g.leases), "counter_keys": len(g.counters), "reserved_keys": len(g.reserved)}
}

func (g *LocalGuard) pruneExpiredLocked(now time.Time) {
	for key, item := range g.counters {
		if !item.expiresAt.IsZero() && !item.expiresAt.After(now) {
			delete(g.counters, key)
		}
	}
	for key, expiresAt := range g.reserved {
		if !expiresAt.After(now) {
			delete(g.reserved, key)
		}
	}
}

type RedisConfig struct {
	Addr     string
	Password string
	DB       int
	Timeout  time.Duration
	Prefix   string
}

type RedisGuard struct {
	cfg  RedisConfig
	pool chan *redisConn
}

type redisConn struct {
	conn   net.Conn
	reader *bufio.Reader
}

func NewRedisGuard(cfg RedisConfig) *RedisGuard {
	if cfg.Timeout <= 0 {
		cfg.Timeout = time.Second
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "gonotify"
	}
	return &RedisGuard{cfg: cfg, pool: make(chan *redisConn, 8)}
}

func (g *RedisGuard) Ping(ctx context.Context) error {
	_, err := g.do(ctx, "PING")
	return err
}

func (g *RedisGuard) Allow(ctx context.Context, key string, limit int, window time.Duration) (Decision, error) {
	if limit <= 0 {
		return Decision{Allowed: true, Remaining: -1}, nil
	}
	if window <= 0 {
		window = time.Second
	}
	redisKey := g.key("rate", key)
	raw, err := g.do(ctx, "EVAL", rateLimitScript, "1", redisKey, strconv.Itoa(limit), strconv.FormatInt(window.Milliseconds(), 10))
	if err != nil {
		return Decision{Allowed: true, Reason: "redis_unavailable", Remaining: -1}, err
	}
	count, _ := raw.(int64)
	if count > int64(limit) {
		return Decision{Allowed: false, Reason: "rate_limited", Remaining: 0}, nil
	}
	return Decision{Allowed: true, Remaining: limit - int(count)}, nil
}

func (g *RedisGuard) Reserve(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if key == "" {
		return true, nil
	}
	if ttl <= 0 {
		ttl = time.Minute
	}
	raw, err := g.do(ctx, "SET", g.key("dedupe", key), "1", "NX", "PX", strconv.FormatInt(ttl.Milliseconds(), 10))
	if err != nil {
		return true, err
	}
	if text, ok := raw.(string); ok && strings.EqualFold(text, "OK") {
		return true, nil
	}
	return false, nil
}

func (g *RedisGuard) Acquire(ctx context.Context, key string, limit int, ttl time.Duration) (ReleaseFunc, Decision, error) {
	if limit <= 0 {
		return func(context.Context) error { return nil }, Decision{Allowed: true, Remaining: -1}, nil
	}
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	redisKey := g.key("lease", key)
	raw, err := g.do(ctx, "EVAL", acquireLeaseScript, "1", redisKey, strconv.Itoa(limit), strconv.FormatInt(ttl.Milliseconds(), 10))
	if err != nil {
		return func(context.Context) error { return nil }, Decision{Allowed: true, Reason: "redis_unavailable", Remaining: -1}, err
	}
	count, _ := raw.(int64)
	if count > int64(limit) {
		return nil, Decision{Allowed: false, Reason: "concurrency_limited", Remaining: 0}, nil
	}
	var once sync.Once
	var releaseErr error
	return func(ctx context.Context) error {
		once.Do(func() {
			_, releaseErr = g.do(ctx, "DECR", redisKey)
		})
		return releaseErr
	}, Decision{Allowed: true, Remaining: limit - int(count)}, nil
}

func (g *RedisGuard) Diagnostics() map[string]any {
	return map[string]any{"kind": "redis", "addr": g.cfg.Addr, "db": g.cfg.DB, "prefix": g.cfg.Prefix}
}

func (g *RedisGuard) key(parts ...string) string {
	all := append([]string{g.cfg.Prefix}, parts...)
	return strings.Join(all, ":")
}

func (g *RedisGuard) do(ctx context.Context, args ...string) (any, error) {
	if strings.TrimSpace(g.cfg.Addr) == "" {
		return nil, errors.New("redis address is empty")
	}
	rc, err := g.getConn(ctx)
	if err != nil {
		return nil, err
	}
	reusable := false
	defer func() {
		if reusable {
			g.putConn(rc)
		} else {
			_ = rc.conn.Close()
		}
	}()
	_ = rc.conn.SetDeadline(time.Now().Add(g.cfg.Timeout))
	if _, err := writeRESP(rc.conn, args...); err != nil {
		return nil, err
	}
	reply, err := readRESP(rc.reader)
	if err != nil {
		return nil, err
	}
	reusable = true
	return reply, nil
}

func (g *RedisGuard) getConn(ctx context.Context) (*redisConn, error) {
	select {
	case rc := <-g.pool:
		return rc, nil
	default:
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", g.cfg.Addr)
	if err != nil {
		return nil, err
	}
	rc := &redisConn{conn: conn, reader: bufio.NewReader(conn)}
	if g.cfg.Password != "" {
		if _, err := writeRESP(conn, "AUTH", g.cfg.Password); err != nil {
			_ = conn.Close()
			return nil, err
		}
		if _, err := readRESP(rc.reader); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	if g.cfg.DB > 0 {
		if _, err := writeRESP(conn, "SELECT", strconv.Itoa(g.cfg.DB)); err != nil {
			_ = conn.Close()
			return nil, err
		}
		if _, err := readRESP(rc.reader); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return rc, nil
}

func (g *RedisGuard) putConn(rc *redisConn) {
	select {
	case g.pool <- rc:
	default:
		_ = rc.conn.Close()
	}
}

const rateLimitScript = "local count = redis.call('INCR', KEYS[1]); if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[2]); end; return count"

const acquireLeaseScript = "local count = redis.call('INCR', KEYS[1]); if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[2]); end; if count > tonumber(ARGV[1]) then redis.call('DECR', KEYS[1]); end; return count"

func writeRESP(conn net.Conn, args ...string) (int, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(arg), arg)
	}
	return conn.Write([]byte(b.String()))
}

func readRESP(r *bufio.Reader) (any, error) {
	prefix, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	switch prefix {
	case '+':
		return line, nil
	case '-':
		return nil, errors.New(line)
	case ':':
		return strconv.ParseInt(line, 10, 64)
	case '$':
		n, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	default:
		return nil, fmt.Errorf("unsupported redis response prefix %q", prefix)
	}
}
