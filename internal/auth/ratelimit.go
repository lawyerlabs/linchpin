package auth

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// RateLimiter implements a token bucket rate limiter per client IP
type RateLimiter struct {
	visitors map[string]*visitor
	mu       sync.RWMutex
	r        rate.Limit // requests per second
	b        int        // burst size
	cleanup  time.Duration
	clientIP *ClientIPResolver
}

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// LoginAttemptLimiter tracks repeated failed login attempts per credential and client IP.
type LoginAttemptLimiter struct {
	attempts    map[string]*loginAttempt
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	lockout     time.Duration
	cleanup     time.Duration
	now         func() time.Time
}

type loginAttempt struct {
	failures     int
	firstFailure time.Time
	blockedUntil time.Time
	lastSeen     time.Time
}

// LoginAttemptResult describes the current state of a login-attempt key.
type LoginAttemptResult struct {
	Limited    bool
	RetryAfter time.Duration
	Remaining  int
}

// NewRateLimiter creates a new rate limiter
// rps: requests per second allowed
// burst: maximum burst size
func NewRateLimiter(rps float64, burst int) *RateLimiter {
	rl := &RateLimiter{
		visitors: make(map[string]*visitor),
		r:        rate.Limit(rps),
		b:        burst,
		cleanup:  3 * time.Minute,
	}

	// Start background cleanup
	go rl.cleanupVisitors()

	return rl
}

// NewLoginAttemptLimiter creates a limiter for repeated failed login attempts.
func NewLoginAttemptLimiter(maxFailures int, window, lockout time.Duration) *LoginAttemptLimiter {
	if maxFailures <= 0 {
		maxFailures = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	if lockout <= 0 {
		lockout = 15 * time.Minute
	}
	cleanup := window + lockout
	if cleanup < time.Second {
		cleanup = time.Second
	}

	limiter := &LoginAttemptLimiter{
		attempts:    make(map[string]*loginAttempt),
		maxFailures: maxFailures,
		window:      window,
		lockout:     lockout,
		cleanup:     cleanup,
		now:         time.Now,
	}
	go limiter.cleanupLoginAttempts()
	return limiter
}

// DefaultLoginAttemptLimiter returns the production failed-login limiter.
func DefaultLoginAttemptLimiter() *LoginAttemptLimiter {
	return NewLoginAttemptLimiter(5, 15*time.Minute, 15*time.Minute)
}

// Check reports whether a credential/IP pair is currently blocked.
func (l *LoginAttemptLimiter) Check(email, ip string) LoginAttemptResult {
	if l == nil {
		return LoginAttemptResult{}
	}

	key := loginAttemptKey(email, ip)
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	attempt, ok := l.attempts[key]
	if !ok {
		return LoginAttemptResult{Remaining: l.maxFailures}
	}
	attempt.lastSeen = now
	if !attempt.blockedUntil.IsZero() && attempt.blockedUntil.After(now) {
		return LoginAttemptResult{
			Limited:    true,
			RetryAfter: attempt.blockedUntil.Sub(now),
			Remaining:  0,
		}
	}
	if now.Sub(attempt.firstFailure) > l.window {
		delete(l.attempts, key)
		return LoginAttemptResult{Remaining: l.maxFailures}
	}
	remaining := l.maxFailures - attempt.failures
	if remaining < 0 {
		remaining = 0
	}
	return LoginAttemptResult{Remaining: remaining}
}

// RecordFailure records one failed login attempt and reports whether the key is now blocked.
func (l *LoginAttemptLimiter) RecordFailure(email, ip string) LoginAttemptResult {
	if l == nil {
		return LoginAttemptResult{}
	}

	key := loginAttemptKey(email, ip)
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	attempt, ok := l.attempts[key]
	if !ok || now.Sub(attempt.firstFailure) > l.window {
		attempt = &loginAttempt{firstFailure: now}
		l.attempts[key] = attempt
	}
	attempt.lastSeen = now
	if !attempt.blockedUntil.IsZero() && attempt.blockedUntil.After(now) {
		return LoginAttemptResult{
			Limited:    true,
			RetryAfter: attempt.blockedUntil.Sub(now),
			Remaining:  0,
		}
	}

	attempt.failures++
	remaining := l.maxFailures - attempt.failures
	if remaining < 0 {
		remaining = 0
	}
	if attempt.failures > l.maxFailures {
		attempt.blockedUntil = now.Add(l.lockout)
		return LoginAttemptResult{
			Limited:    true,
			RetryAfter: l.lockout,
			Remaining:  0,
		}
	}
	return LoginAttemptResult{Remaining: remaining}
}

// Reset clears failed attempts for a credential/IP pair after a successful login.
func (l *LoginAttemptLimiter) Reset(email, ip string) {
	if l == nil {
		return
	}

	l.mu.Lock()
	delete(l.attempts, loginAttemptKey(email, ip))
	l.mu.Unlock()
}

func (l *LoginAttemptLimiter) cleanupLoginAttempts() {
	for {
		time.Sleep(l.cleanup)
		now := l.now()

		l.mu.Lock()
		for key, attempt := range l.attempts {
			if now.Sub(attempt.lastSeen) > l.window+l.lockout {
				delete(l.attempts, key)
			}
		}
		l.mu.Unlock()
	}
}

func loginAttemptKey(email, ip string) string {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" {
		normalizedEmail = "<blank>"
	}
	normalizedIP := strings.TrimSpace(ip)
	if normalizedIP == "" {
		normalizedIP = "<unknown>"
	}
	return normalizedEmail + "|" + normalizedIP
}

// getVisitor returns the rate limiter for the given IP
func (rl *RateLimiter) getVisitor(ip string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	v, exists := rl.visitors[ip]
	if !exists {
		limiter := rate.NewLimiter(rl.r, rl.b)
		rl.visitors[ip] = &visitor{limiter: limiter, lastSeen: time.Now()}
		return limiter
	}

	v.lastSeen = time.Now()
	return v.limiter
}

// cleanupVisitors removes stale visitor entries
func (rl *RateLimiter) cleanupVisitors() {
	for {
		time.Sleep(rl.cleanup)

		rl.mu.Lock()
		for ip, v := range rl.visitors {
			if time.Since(v.lastSeen) > rl.cleanup {
				delete(rl.visitors, ip)
			}
		}
		rl.mu.Unlock()
	}
}

// ClientIPResolver derives the client IP for a request. Forwarding headers are
// read only when the immediate peer is in a configured trusted proxy CIDR, so a
// client that connects directly cannot spoof its address. The zero value and a
// nil resolver trust no proxies.
type ClientIPResolver struct {
	trusted []*net.IPNet
}

// NewClientIPResolver parses a comma-separated list of trusted proxy CIDRs
// (for example "172.20.0.0/16"). An empty value trusts no proxies.
func NewClientIPResolver(raw string) (*ClientIPResolver, error) {
	var trusted []*net.IPNet
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		_, network, err := net.ParseCIDR(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS entry %q: must be a CIDR such as 172.20.0.0/16", entry)
		}
		trusted = append(trusted, network)
	}
	return &ClientIPResolver{trusted: trusted}, nil
}

// Resolve returns the normalized client IP for r. Malformed forwarding data
// falls back to the immediate peer address.
func (c *ClientIPResolver) Resolve(r *http.Request) string {
	peerAddr := hostOnly(r.RemoteAddr)
	peer := net.ParseIP(peerAddr)
	if peer == nil {
		return peerAddr
	}
	if !c.isTrusted(peer) {
		return peer.String()
	}

	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		return c.forwardedClient(strings.Join(xff, ","), peer.String())
	}
	if xri := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); xri != nil {
		return xri.String()
	}
	return peer.String()
}

// forwardedClient walks X-Forwarded-For right to left, skipping trusted proxy
// hops, and returns the first untrusted hop. Proxies append to the right, so
// that hop is the closest address not controlled by the client. A malformed
// hop anywhere in the chain makes the header untrustworthy, so the peer is used.
func (c *ClientIPResolver) forwardedClient(xff, peer string) string {
	hops := strings.Split(xff, ",")
	var origin net.IP
	for i := len(hops) - 1; i >= 0; i-- {
		hop := net.ParseIP(strings.TrimSpace(hops[i]))
		if hop == nil {
			return peer
		}
		origin = hop
		if !c.isTrusted(hop) {
			return hop.String()
		}
	}
	// Every hop is a trusted proxy, so the left-most entry is the originating client.
	return origin.String()
}

func (c *ClientIPResolver) isTrusted(ip net.IP) bool {
	if c == nil {
		return false
	}
	for _, network := range c.trusted {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func hostOnly(remoteAddr string) string {
	addr := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// WithClientIPResolver sets how Middleware derives the rate-limit key.
func (rl *RateLimiter) WithClientIPResolver(resolver *ClientIPResolver) *RateLimiter {
	rl.clientIP = resolver
	return rl
}

// Middleware returns a rate limiting middleware handler
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := rl.clientIP.Resolve(r)
		limiter := rl.getVisitor(ip)

		// Get current token state for headers
		now := time.Now()
		reservation := limiter.ReserveN(now, 1)
		if !reservation.OK() {
			// This shouldn't happen with a properly configured limiter
			http.Error(w, `{"error":"rate_limit_exceeded","message":"Too many requests. Please try again later."}`, http.StatusTooManyRequests)
			return
		}

		delay := reservation.DelayFrom(now)
		if delay > 0 {
			// We need to wait, which means we've exceeded the rate
			reservation.CancelAt(now)

			// Calculate when the limiter will have tokens again
			retryAfter := retryAfterSeconds(delay)

			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.b))
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(delay).Unix(), 10))
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate_limit_exceeded","message":"Too many requests. Please try again later.","retry_after":` + strconv.Itoa(retryAfter) + `}`))
			return
		}

		// Add rate limit headers
		tokens := nonNegativeTokenCount(limiter.Tokens())
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.b))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(tokens))

		next.ServeHTTP(w, r)
	})
}

const (
	defaultRateLimitRequestsPerMinute = 600.0
	defaultRateLimitBurst             = 120
)

// DefaultRateLimiter returns a rate limiter with default settings.
// The burst budget must tolerate one authenticated workspace page load, which
// can fan out across dashboard, banking, review, and reporting endpoints.
func DefaultRateLimiter() *RateLimiter {
	return NewRateLimiter(defaultRateLimitRequestsPerMinute/60.0, defaultRateLimitBurst)
}

func retryAfterSeconds(delay time.Duration) int {
	retryAfter := int(delay.Seconds()) + 1
	if retryAfter < 1 {
		return 1
	}
	return retryAfter
}

func nonNegativeTokenCount(tokens float64) int {
	remaining := int(tokens)
	if remaining < 0 {
		return 0
	}
	return remaining
}
