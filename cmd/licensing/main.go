// Command licensing runs the entitlement authority behind the operator's TLS proxy.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/modules"
)

type authority struct {
	db      *pgxpool.Pool
	signing ed25519.PrivateKey
	billing []byte
	// send mails a code from the given sender (nil: the configured one); nil when SMTP is not configured.
	send func(ctx context.Context, from *mail.Address, msg email.Message) error
	// pepper is a server secret mixed into every code hash.
	pepper                                      []byte
	clientIP                                    *auth.ClientIPResolver
	ipLimit, emailLimit, sendLimit, verifyLimit *limiter
}
type event struct {
	modules.Scope
	Revision    int64  `json:"revision"`
	Active      bool   `json:"active"`
	PaidThrough int64  `json:"paid_through"`
	TokenHash   string `json:"installation_token_sha256"`
}

func (a *authority) billingEvent(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil {
		http.Error(w, "invalid event", http.StatusBadRequest)
		return
	}
	signature, err := hex.DecodeString(r.Header.Get("X-Linchpin-Signature"))
	mac := hmac.New(sha256.New, a.billing)
	mac.Write(body)
	if err != nil || !hmac.Equal(signature, mac.Sum(nil)) {
		http.Error(w, "invalid event signature", http.StatusUnauthorized)
		return
	}
	var e event
	if err = json.Unmarshal(body, &e); err != nil || !e.Valid() || e.Revision < 1 || e.Active && e.PaidThrough <= 0 {
		http.Error(w, "invalid entitlement event", http.StatusBadRequest)
		return
	}
	hash, err := hex.DecodeString(e.TokenHash)
	if err != nil || len(hash) != sha256.Size {
		http.Error(w, "invalid installation credential digest", http.StatusBadRequest)
		return
	}
	conflict, err := a.applyEvent(r.Context(), e, hash)
	if err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	if conflict {
		http.Error(w, "conflicting event revision", http.StatusConflict)
		return
	}
	w.WriteHeader(204)
}
func (a *authority) check(w http.ResponseWriter, r *http.Request) {
	var s modules.Scope
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&s); err != nil || !s.Valid() {
		http.Error(w, "invalid scope", http.StatusBadRequest)
		return
	}
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || bearer == "" {
		http.Error(w, "credential required", http.StatusUnauthorized)
		return
	}
	var stored []byte
	var until int64
	g := modules.Grant{Scope: s, Issued: time.Now().Unix()}
	err := a.loadGrant(r.Context(), s, &g, &until, &stored)
	hash := sha256.Sum256([]byte(bearer))
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hmac.Equal(hash[:], stored) {
		http.Error(w, "unknown grant", http.StatusForbidden)
		return
	}
	if err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	g.Active = g.Active && until > g.Issued
	g.Expires = g.Issued + 3600
	if g.Active && until < g.Expires {
		g.Expires = until
	}
	receipt, err := modules.Sign(a.signing, g)
	if err != nil {
		http.Error(w, "signing unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.WriteString(w, receipt); err != nil {
		log.Printf("write license response: %v", err)
	}
}

// health answers 200 while the database answers, so the container healthcheck can see a dead store.
func (a authority) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.db.Ping(ctx); err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, "ok")
}
func run() error {
	key, err := base64.StdEncoding.DecodeString(os.Getenv("LINCHPIN_LICENSING_SIGNING_SEED"))
	if err != nil || len(key) != ed25519.SeedSize {
		return errors.New("set a base64 Ed25519 signing seed")
	}
	secret := os.Getenv("LINCHPIN_BILLING_EVENT_SECRET")
	if len(secret) < 32 {
		return errors.New("set LINCHPIN_BILLING_EVENT_SECRET to a random secret of at least 32 bytes")
	}
	pool, err := openStore(context.Background())
	if err != nil {
		return err
	}
	defer pool.Close()
	clientIP, err := auth.NewClientIPResolver(os.Getenv("LINCHPIN_LICENSING_TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return err
	}
	a := newAuthority(pool, ed25519.NewKeyFromSeed(key), []byte(secret), clientIP)
	if err = a.configureUnlock(&email.DefaultMailSender{}); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", a.health)
	mux.HandleFunc("POST /v1/events", a.billingEvent)
	mux.HandleFunc("POST /v1/check", a.check)
	mux.HandleFunc("POST /v1/unlock/start", a.unlockStart)
	mux.HandleFunc("POST /v1/unlock/confirm", a.unlockConfirm)
	mux.HandleFunc("POST /v1/codes/start", a.codesStart)
	mux.HandleFunc("POST /v1/codes/verify", a.codesVerify)
	addr := os.Getenv("LINCHPIN_LICENSING_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}
	server := http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second}
	return server.ListenAndServe()
}

// openStore connects to the licensing database and creates its schema.
func openStore(ctx context.Context) (*pgxpool.Pool, error) {
	url := os.Getenv("LINCHPIN_LICENSING_DATABASE_URL")
	if url == "" {
		return nil, errors.New("missing licensing database URL")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err = ensureSchema(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func newAuthority(db *pgxpool.Pool, signing ed25519.PrivateKey, billing []byte, clientIP *auth.ClientIPResolver) authority {
	// Per IP (or IPv6 /64): 10 codes then one every 6 minutes. Per email: 3 then one every 10 minutes. All: 30 a minute.
	// App verifies per IP: 20 then one every 6 seconds, to slow guessing across many emails or refs.
	return authority{db: db, signing: signing, billing: billing, clientIP: clientIP, ipLimit: newLimiter(6*time.Minute, 10), emailLimit: newLimiter(10*time.Minute, 3), sendLimit: newLimiter(2*time.Second, 30), verifyLimit: newLimiter(6*time.Second, 20)}
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "keygen" {
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("LINCHPIN_LICENSING_SIGNING_SEED=%s\nLINCHPIN_LICENSING_PUBLIC_KEY=%s\n", base64.StdEncoding.EncodeToString(key.Seed()), base64.StdEncoding.EncodeToString(pub))
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "app" {
		pool, err := openStore(context.Background())
		if err == nil {
			err = appCommand(context.Background(), pool, os.Args[2:], os.Stdout)
			pool.Close()
		}
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
