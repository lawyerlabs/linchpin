package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/email"
)

const maxRefLength = 128

var appIDPattern = regexp.MustCompile(`^[a-z0-9-]{2,40}$`)

// codeApp is a registered app allowed to send and verify codes.
type codeApp struct {
	ID, Name, Subject string
	From              *mail.Address
	Consent           *string // nil: do not record leads
}

type codeRequest struct {
	Email string `json:"email"`
	Ref   string `json:"ref"`
	Code  string `json:"code,omitempty"`
}

func appKeyHash(key string) []byte {
	h := sha256.Sum256([]byte(key))
	return h[:]
}

func appKeyMatches(key string, stored []byte) bool { return hmac.Equal(appKeyHash(key), stored) }

func newAppKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// appScope keys a code to one app and ref; app ids have no colon, so the ref cannot spill into another app's scope.
func appScope(app, ref string) string { return "app:" + app + ":" + ref }

func parseFrom(s string) (*mail.Address, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(s))
	if err != nil {
		return nil, errors.New("--from must be an address or Name <address>")
	}
	return addr, nil
}

func (app codeApp) message(code string) email.Message {
	name := app.Name
	if name == "" {
		name = app.ID
	}
	return email.Message{Subject: app.Subject,
		Text: "Your " + name + " code is " + code + ". It expires in 10 minutes.\n\nIf you did not ask for this code, ignore this email."}
}

// authApp resolves the bearer app key by its SHA-256 digest; plaintext keys are never stored.
func (a *authority) authApp(w http.ResponseWriter, r *http.Request) (codeApp, bool) {
	var app codeApp
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || key == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return app, false
	}
	var name *string
	var from string
	var stored []byte
	hash := appKeyHash(key)
	err := a.db.QueryRow(r.Context(), "SELECT id,display_name,from_address,subject,consent,key_hash FROM code_apps WHERE key_hash=$1 AND NOT disabled", hash).Scan(&app.ID, &name, &from, &app.Subject, &app.Consent, &stored)
	// The index lookup already matched; the constant-time check keeps the final decision off a variable-time compare.
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !appKeyMatches(key, stored) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return app, false
	}
	if err == nil {
		app.From, err = mail.ParseAddress(from)
	}
	if err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return app, false
	}
	if name != nil {
		app.Name = *name
	}
	return app, true
}

func readCodeRequest(w http.ResponseWriter, r *http.Request) (codeRequest, bool) {
	var c codeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&c); err != nil || len(c.Ref) > maxRefLength {
		return c, false
	}
	var ok bool
	c.Email, ok = normalizeEmail(c.Email)
	return c, ok
}

func (a *authority) codesStart(w http.ResponseWriter, r *http.Request) {
	app, ok := a.authApp(w, r)
	if !ok {
		return
	}
	c, ok := readCodeRequest(w, r)
	if !ok {
		http.Error(w, "invalid code request", http.StatusBadRequest)
		return
	}
	if a.send == nil {
		http.Error(w, "email codes are not configured", http.StatusServiceUnavailable)
		return
	}
	if !a.allowStart(r, "app:"+app.ID+":", c.Email) {
		w.Header().Set("Retry-After", "600")
		http.Error(w, "too many code requests", http.StatusTooManyRequests)
		return
	}
	a.sendCode(w, r, "app "+app.ID, appScope(app.ID, c.Ref), c.Email, app.From, app.message)
}

func (a *authority) codesVerify(w http.ResponseWriter, r *http.Request) {
	app, ok := a.authApp(w, r)
	if !ok {
		return
	}
	c, ok := readCodeRequest(w, r)
	if !ok || len(c.Code) != 6 {
		http.Error(w, "invalid code request", http.StatusBadRequest)
		return
	}
	if !a.verifyLimit.allow("app:" + app.ID + ":" + ipKey(a.clientIP.Resolve(r))) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many verify requests", http.StatusTooManyRequests)
		return
	}
	err := a.confirmCode(r.Context(), appScope(app.ID, c.Ref), c.Email, c.Code, func(tx pgx.Tx) error {
		if app.Consent == nil {
			return nil
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO code_leads(app,email,ref,confirmed_at,consent) VALUES($1,$2,$3,now(),$4)
 ON CONFLICT(app,email,ref) DO UPDATE SET confirmed_at=excluded.confirmed_at,consent=excluded.consent`, app.ID, c.Email, c.Ref, *app.Consent)
		return err
	})
	w.Header().Set("Cache-Control", "no-store")
	if errors.Is(err, errBadCode) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"verified":false}`)
		return
	}
	if err != nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Verified bool   `json:"verified"`
		Email    string `json:"email"`
		Ref      string `json:"ref"`
	}{true, c.Email, c.Ref})
}

// appCommand runs `licensing app add|rotate|disable|list`. Only `add` and `rotate` print a key, once.
func appCommand(ctx context.Context, db *pgxpool.Pool, args []string, out io.Writer) error {
	usage := errors.New("usage: app add <id> --name <name> --from <address> --subject <subject> [--consent <label>] | app rotate <id> | app disable <id> | app list")
	if len(args) == 0 {
		return usage
	}
	if args[0] == "list" {
		return listApps(ctx, db, out)
	}
	if len(args) < 2 || !appIDPattern.MatchString(args[1]) {
		return usage
	}
	id := args[1]
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("app add", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		name := fs.String("name", "", "display name used in the email body")
		from := fs.String("from", "", "sender, a Brevo-verified address")
		subject := fs.String("subject", "", "email subject")
		consent := fs.String("consent", "", "consent label; empty records no leads")
		if err := fs.Parse(args[2:]); err != nil || fs.NArg() != 0 {
			return usage
		}
		addr, err := parseFrom(*from)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*subject) == "" || strings.ContainsAny(*subject+*name, "\r\n") {
			return errors.New("--subject is required and must be one line")
		}
		var consentLabel *string
		if c := strings.TrimSpace(*consent); c != "" {
			consentLabel = &c
		}
		key, err := newAppKey()
		if err != nil {
			return err
		}
		if _, err = db.Exec(ctx, "INSERT INTO code_apps(id,key_hash,display_name,from_address,subject,consent) VALUES($1,$2,NULLIF($3,''),$4,$5,$6)", id, appKeyHash(key), strings.TrimSpace(*name), addr.String(), strings.TrimSpace(*subject), consentLabel); err != nil {
			return fmt.Errorf("add app %s: %w", id, err)
		}
		_, err = fmt.Fprintf(out, "CODE_APP_KEY=%s\n", key)
		return err
	case "rotate":
		key, err := newAppKey()
		if err != nil {
			return err
		}
		if err = updateApp(ctx, db, "UPDATE code_apps SET key_hash=$2 WHERE id=$1", id, appKeyHash(key)); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "CODE_APP_KEY=%s\n", key)
		return err
	case "disable":
		return updateApp(ctx, db, "UPDATE code_apps SET disabled=true WHERE id=$1", id)
	}
	return usage
}

func updateApp(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		err = errors.New("no such app")
	}
	return err
}

func listApps(ctx context.Context, db *pgxpool.Pool, out io.Writer) error {
	rows, err := db.Query(ctx, "SELECT id,coalesce(display_name,''),from_address,subject,coalesce(consent,''),disabled,created_at FROM code_apps ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tFROM\tSUBJECT\tCONSENT\tDISABLED\tCREATED")
	for rows.Next() {
		var id, name, from, subject, consent string
		var disabled bool
		var created any
		if err = rows.Scan(&id, &name, &from, &subject, &consent, &disabled, &created); err != nil {
			return err
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%t\t%v\n", id, name, from, subject, consent, disabled, created)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return tw.Flush()
}
