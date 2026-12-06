package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/modules"
	gomail "github.com/wneessen/go-mail"
	"golang.org/x/time/rate"
)

const (
	codeTTL         = 10 * time.Minute
	maxCodeAttempts = 5
	maxEmailLength  = 254
	unlockSource    = "self-hosted-unlock"
	// unlockConsent names the wording shown at unlock; bump it when that wording changes.
	unlockConsent = "unlock-v1"
)

var errBadCode = errors.New("invalid, expired or locked code")

type unlockRequest struct {
	Installation string `json:"installation"`
	Workspace    string `json:"workspace"`
	Email        string `json:"email"`
	Code         string `json:"code,omitempty"`
}

// readUnlock parses and normalizes an unlock body; the email is lower-cased so limits and leads match one address.
func readUnlock(w http.ResponseWriter, r *http.Request) (unlockRequest, bool) {
	var u unlockRequest
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&u)
	installation, ierr := uuid.Parse(u.Installation)
	workspace, werr := uuid.Parse(u.Workspace)
	if err != nil || ierr != nil || werr != nil || len(u.Email) > maxEmailLength {
		return u, false
	}
	addr, err := mail.ParseAddress(u.Email)
	if err != nil || addr.Name != "" || addr.Address != strings.TrimSpace(u.Email) {
		return u, false
	}
	// Canonical forms, so {braced}, urn:uuid: and upper-case IDs name the same scope as the receipt.
	u.Installation, u.Workspace, u.Email = installation.String(), workspace.String(), strings.ToLower(addr.Address)
	return u, true
}

func (a *authority) unlockStart(w http.ResponseWriter, r *http.Request) {
	u, ok := readUnlock(w, r)
	if !ok {
		http.Error(w, "invalid unlock request", http.StatusBadRequest)
		return
	}
	if a.send == nil {
		http.Error(w, "email unlock is not configured", http.StatusServiceUnavailable)
		return
	}
	if !a.allowStart(r, u.Email) {
		w.Header().Set("Retry-After", "600")
		http.Error(w, "too many unlock requests", http.StatusTooManyRequests)
		return
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	salt := make([]byte, 16)
	if _, serr := rand.Read(salt); err != nil || serr != nil {
		http.Error(w, "code generation unavailable", http.StatusInternalServerError)
		return
	}
	code := fmt.Sprintf("%06d", n.Int64())
	if err := a.saveCode(r.Context(), u, salt, hashCode(a.pepper, salt, code), time.Now().Add(codeTTL)); err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := a.send(r.Context(), u.Email, code); err != nil {
		// go-mail send errors carry the recipient address, so log only their SMTP reply code.
		var se *gomail.SendError
		if errors.As(err, &se) {
			log.Printf("send unlock code failed (SMTP reply %d)", se.ErrorCode())
		} else {
			log.Print("send unlock code failed before an SMTP reply")
		}
		http.Error(w, "email unavailable", http.StatusBadGateway)
		return
	}
	// Same answer for new and known addresses, so the endpoint does not reveal leads.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = io.WriteString(w, `{"status":"code_sent"}`)
}

func (a *authority) unlockConfirm(w http.ResponseWriter, r *http.Request) {
	u, ok := readUnlock(w, r)
	if !ok || len(u.Code) != 6 {
		http.Error(w, "invalid unlock request", http.StatusBadRequest)
		return
	}
	g := modules.Grant{Scope: modules.Scope{Installation: u.Installation, Workspace: u.Workspace, Module: modules.PerpetualModule}, Active: true, Revision: 1, Issued: time.Now().Unix(), Perpetual: true}
	err := a.confirmCode(r.Context(), u, func(salt, hash []byte) bool { return hmac.Equal(hashCode(a.pepper, salt, u.Code), hash) })
	if errors.Is(err, errBadCode) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	receipt, err := modules.Sign(a.signing, g)
	if err != nil {
		http.Error(w, "signing unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, receipt)
}

// allowStart spends one token per IP (IPv6 /64), per email and from the global send cap.
func (a *authority) allowStart(r *http.Request, email string) bool {
	// Global cap first, so a request it refuses does not spend the victim email's token.
	return a.sendLimit.allow("") && a.ipLimit.allow(ipKey(a.clientIP.Resolve(r))) && a.emailLimit.allow(email)
}

// hashCode keys the HMAC with the server pepper and the request salt, so a database copy alone cannot brute-force codes.
func hashCode(pepper, salt []byte, code string) []byte {
	mac := hmac.New(sha256.New, append(append([]byte{}, pepper...), salt...))
	mac.Write([]byte(code))
	return mac.Sum(nil)
}

// limiter is a per-key token bucket.
// shortcut: in-memory, so limits are per process and reset on restart; move to the database before running more than one instance.
type limiter struct {
	mu      sync.Mutex
	every   time.Duration
	burst   int
	buckets map[string]*rate.Limiter
}

const maxBuckets = 100_000

// ipKey groups IPv6 clients by /64, the block one subscriber usually holds.
func ipKey(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil {
		return addr
	}
	if ip.To4() != nil {
		return ip.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

func newLimiter(every time.Duration, burst int) *limiter {
	return &limiter{every: every, burst: burst, buckets: map[string]*rate.Limiter{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= maxBuckets {
			// A full bucket behaves like a new one, so dropping it loses no limit.
			for k, old := range l.buckets {
				if old.Tokens() >= float64(l.burst) {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= maxBuckets {
				return false // Fail closed rather than grow without bound.
			}
		}
		b = rate.NewLimiter(rate.Every(l.every), l.burst)
		l.buckets[key] = b
	}
	return b.Allow()
}

// loadUnlockSMTP reads the authority's own SMTP settings, so it never picks up an app's SMTP_* values.
// TLS is mandatory: "starttls" (default, port 587) or "implicit" (port 465). It returns nil when no host is set.
func loadUnlockSMTP() (*email.SMTPConfig, error) {
	host := strings.TrimSpace(os.Getenv("LINCHPIN_LICENSING_SMTP_HOST"))
	if host == "" {
		return nil, nil
	}
	c := &email.SMTPConfig{Host: host, Port: 587, Username: strings.TrimSpace(os.Getenv("LINCHPIN_LICENSING_SMTP_USER")), Password: os.Getenv("LINCHPIN_LICENSING_SMTP_PASSWORD"), FromName: "Linchpin", UseTLS: true}
	from, err := mail.ParseAddress(strings.TrimSpace(os.Getenv("LINCHPIN_LICENSING_SMTP_FROM")))
	if err != nil {
		return nil, errors.New("set LINCHPIN_LICENSING_SMTP_FROM to a sender address")
	}
	c.FromEmail = from.Address
	if from.Name != "" {
		c.FromName = from.Name
	}
	if raw := strings.TrimSpace(os.Getenv("LINCHPIN_LICENSING_SMTP_PORT")); raw != "" {
		if c.Port, err = strconv.Atoi(raw); err != nil || c.Port <= 0 || c.Port > 65535 {
			return nil, errors.New("invalid LINCHPIN_LICENSING_SMTP_PORT")
		}
	}
	// internal/email uses implicit TLS on 465 and mandatory STARTTLS elsewhere when UseTLS is set.
	switch mode := strings.ToLower(strings.TrimSpace(os.Getenv("LINCHPIN_LICENSING_SMTP_TLS"))); {
	case (mode == "" || mode == "starttls") && c.Port != 465, mode == "implicit" && c.Port == 465:
	default:
		return nil, errors.New("LINCHPIN_LICENSING_SMTP_TLS must be starttls (not on port 465) or implicit (port 465)")
	}
	return c, nil
}

// loadCodePepper reads LINCHPIN_LICENSING_CODE_PEPPER, a base64 secret of at least 32 bytes.
func loadCodePepper() ([]byte, error) {
	pepper, err := base64.StdEncoding.DecodeString(os.Getenv("LINCHPIN_LICENSING_CODE_PEPPER"))
	if err != nil || len(pepper) < 32 {
		return nil, errors.New("email unlock needs LINCHPIN_LICENSING_CODE_PEPPER: base64 of at least 32 random bytes")
	}
	return pepper, nil
}

// configureUnlock turns on email unlock when SMTP is set; it then requires the code pepper.
func (a *authority) configureUnlock(sender email.MailSender) error {
	smtp, err := loadUnlockSMTP()
	if err != nil || smtp == nil {
		return err
	}
	if a.pepper, err = loadCodePepper(); err != nil {
		return err
	}
	a.send = smtpSender(smtp, sender)
	return nil
}

func smtpSender(c *email.SMTPConfig, sender email.MailSender) func(context.Context, string, string) error {
	return func(_ context.Context, to, code string) error {
		m, err := email.NewMsg(c, email.Message{To: to, Subject: "Your Linchpin AI unlock code",
			Text: "Your code to unlock the Linchpin AI assistant is " + code + ". It expires in 10 minutes.\n\nIf you did not ask for this code, ignore this email."})
		if err != nil {
			return err
		}
		return sender.SendMail(c, m)
	}
}
