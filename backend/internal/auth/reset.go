package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reset-flow sentinels.
var (
	// ErrInvalidResetCode: no live request, wrong code, expired, or the attempt
	// ceiling was burned. Deliberately one error for all of them — telling the
	// caller which would help a guesser more than a user.
	ErrInvalidResetCode = errors.New("invalid reset code")
	// errResetThrottled is internal: the caller still answers 204, or the
	// throttle itself becomes an enumeration oracle.
	errResetThrottled = errors.New("reset code already issued recently")
)

const (
	// resetTTL is short on purpose: the code sits in a mailbox, which is the
	// weakest link in the chain.
	resetTTL = 15 * time.Minute
	// resetMaxAttempts bounds guessing against the 6-digit space. Five tries
	// against 10^6 is negligible, and it is well above honest mistyping.
	resetMaxAttempts = 5
	// resetMinInterval throttles re-issue. Each new code retires the previous
	// one, so without this a loop keeps invalidating the victim's real code
	// between reading the email and typing it.
	//
	// ponytail: per user, in the row we already lock. Add IP-level throttling
	// middleware when a second endpoint needs it.
	resetMinInterval = 60 * time.Second
)

// RequestPasswordReset issues a reset code and emails it.
//
// It returns nil whether or not the email is registered. The endpoint is
// unauthenticated, so a "no such user" response would turn it into an account
// enumeration oracle; the caller always answers 204.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	if !validEmail(email) {
		return ErrInvalidInput
	}
	user, err := s.repo.GetUserByEmail(ctx, normalizeEmail(email))
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil // silently succeed; see doc comment
		}
		return err
	}

	return s.sendCode(ctx, user, purposeReset)
}

// Code purposes. A code only redeems for the purpose it was issued for.
const (
	purposeReset  = "reset"
	purposeVerify = "verify"
)

// sendCode issues a 6-digit code for purpose and emails it.
func (s *Service) sendCode(ctx context.Context, user *User, purpose string) error {
	code, err := newResetCode()
	if err != nil {
		return err
	}
	// One live code per user and purpose: issuing a second must retire the
	// first, or an old email stays usable for its whole TTL after the user asked again.
	if err := s.repo.CreateCode(ctx, user.ID, purpose, hashToken(code), time.Now().Add(resetTTL)); err != nil {
		if errors.Is(err, errResetThrottled) {
			return nil // the previous code is still live and still in their inbox
		}
		return err
	}

	if s.mail == nil {
		// No sender wired at all (a Service built by a test). The code is
		// already persisted, so log rather than fail the request.
		slog.Warn("code issued with no mail sender configured", "user_id", user.ID, "purpose", purpose)
		return nil
	}
	subject, lead := "Your Financi-Ally reset code", "Use this code to set a new Financi-Ally password:"
	if purpose == purposeVerify {
		subject, lead = "Confirm your Financi-Ally email", "Use this code to confirm your email for Financi-Ally:"
	}
	// Off the request path: a registered address would otherwise wait on a
	// provider POST while an unregistered one answered instantly, and a provider
	// error would surface as a 500 only registered addresses can produce.
	to, html := user.Email, codeEmailHTML(lead, code)
	go func() {
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := s.mail.Send(sendCtx, to, subject, html); err != nil {
			slog.Error("send code email", "error", err, "purpose", purpose)
		}
	}()
	return nil
}

// ResendVerification emails a fresh verification code; a no-op once verified.
func (s *Service) ResendVerification(ctx context.Context, userID string) error {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || user.EmailVerified {
		return err
	}
	return s.sendCode(ctx, user, purposeVerify)
}

// VerifyEmail redeems a verification code. The caller's access token still
// says unverified; the client refreshes to pick up the new flag.
func (s *Service) VerifyEmail(ctx context.Context, userID, code string) error {
	if err := s.repo.ConsumeCode(ctx, userID, purposeVerify, hashToken(strings.TrimSpace(code)), resetMaxAttempts); err != nil {
		return err
	}
	_, err := s.repo.db.Exec(ctx, `UPDATE users SET email_verified_at = now() WHERE id = $1 AND email_verified_at IS NULL`, userID)
	return err
}

// ResetPassword verifies the code, sets the new password, and starts a session.
//
// Every existing refresh token is revoked: a reset is the remedy for a
// compromised account, so sessions the attacker may hold must not survive it.
// The user is signed in on this device from the returned session.
func (s *Service) ResetPassword(ctx context.Context, email, code, newPassword string) (*Session, error) {
	if !validEmail(email) || len(newPassword) < minPasswordLen {
		return nil, ErrInvalidInput
	}
	user, err := s.repo.GetUserByEmail(ctx, normalizeEmail(email))
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrInvalidResetCode // same error as a bad code; no enumeration
		}
		return nil, err
	}

	// Hash before consuming: a transient argon2 failure would otherwise burn
	// the user's only code while changing nothing.
	hash, err := HashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ConsumeCode(ctx, user.ID, purposeReset, hashToken(strings.TrimSpace(code)), resetMaxAttempts); err != nil {
		return nil, err
	}
	if err := s.repo.SetPasswordAndRevokeSessions(ctx, user.ID, hash); err != nil {
		return nil, err
	}
	user.PasswordHash, user.EmailVerified = &hash, true // the code proved the mailbox
	return s.issueSession(ctx, user)
}

// newResetCode returns a uniformly random 6-digit code. crypto/rand, not
// math/rand: this code is a credential.
func newResetCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate reset code: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func codeEmailHTML(lead, code string) string {
	return `<div style="font-family:system-ui,sans-serif;font-size:16px;color:#1A1F2E">
  <p>` + lead + `</p>
  <p style="font-size:32px;font-weight:700;letter-spacing:6px;font-family:ui-monospace,monospace">` +
		html.EscapeString(code) + `</p>
  <p style="color:#5A6379">It expires in 15 minutes. If you didn't ask for it, you can ignore this email — nothing has changed.</p>
</div>`
}

// ─── Persistence ────────────────────────────────────────────────────────────

// CreateCode retires any live code for the user and stores a new one,
// in one transaction so the two can never both be live.
//
// Returns errResetThrottled when a live code was issued less than
// resetMinInterval ago. Serialized per user, so concurrent requests can't both pass.
func (r *Repo) CreateCode(ctx context.Context, userID, purpose string, codeHash []byte, expiresAt time.Time) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin reset tx: %w", err)
	}
	defer tx.Rollback(ctx) // noop after commit

	// FOR UPDATE below locks nothing when no row exists yet, so two first-ever
	// requests would both insert. Serialize on the user id instead.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, userID); err != nil {
		return fmt.Errorf("lock reset issue: %w", err)
	}

	var recent bool
	err = tx.QueryRow(ctx, `
		SELECT created_at > now() - make_interval(secs => $2)
		  FROM password_resets
		 WHERE user_id = $1 AND purpose = $3 AND consumed_at IS NULL AND expires_at > now()
		 ORDER BY created_at DESC
		 LIMIT 1
		   FOR UPDATE`, userID, resetMinInterval.Seconds(), purpose).Scan(&recent)
	switch {
	case errors.Is(err, pgx.ErrNoRows): // no live code; carry on
	case err != nil:
		return fmt.Errorf("check recent reset: %w", err)
	case recent:
		return errResetThrottled
	}

	if _, err := tx.Exec(ctx,
		`UPDATE password_resets SET consumed_at = now()
		  WHERE user_id = $1 AND purpose = $2 AND consumed_at IS NULL`, userID, purpose); err != nil {
		return fmt.Errorf("retire previous resets: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO password_resets (user_id, code_hash, expires_at, purpose) VALUES ($1, $2, $3, $4)`,
		userID, codeHash, expiresAt, purpose); err != nil {
		return fmt.Errorf("create password reset: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit reset tx: %w", err)
	}
	return nil
}

// ConsumeCode validates the presented code against the user's live
// request and marks it used. A wrong code burns an attempt; exhausting the
// ceiling retires the request outright so guessing cannot continue.
//
// The row is locked FOR UPDATE, so two concurrent guesses can't each see
// attempts=4 and both get a try.
func (r *Repo) ConsumeCode(ctx context.Context, userID, purpose string, codeHash []byte, maxAttempts int) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin consume tx: %w", err)
	}
	defer tx.Rollback(ctx) // noop after commit

	var id string
	var storedHash []byte
	var attempts int
	err = tx.QueryRow(ctx, `
		SELECT id, code_hash, attempts
		  FROM password_resets
		 WHERE user_id = $1 AND purpose = $2 AND consumed_at IS NULL AND expires_at > now()
		 ORDER BY created_at DESC
		 LIMIT 1
		   FOR UPDATE`, userID, purpose).Scan(&id, &storedHash, &attempts)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidResetCode
		}
		return fmt.Errorf("load password reset: %w", err)
	}

	// Constant-time: the hashes are equal-length digests, and a timing signal
	// here would leak a prefix of the correct code.
	if subtle.ConstantTimeCompare(storedHash, codeHash) != 1 {
		attempts++
		consumed := "NULL"
		if attempts >= maxAttempts {
			consumed = "now()"
		}
		if _, err := tx.Exec(ctx,
			`UPDATE password_resets SET attempts = $2, consumed_at = `+consumed+` WHERE id = $1`,
			id, attempts); err != nil {
			return fmt.Errorf("record failed attempt: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit failed attempt: %w", err)
		}
		return ErrInvalidResetCode
	}

	if _, err := tx.Exec(ctx, `UPDATE password_resets SET consumed_at = now() WHERE id = $1`, id); err != nil {
		return fmt.Errorf("consume password reset: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit consume tx: %w", err)
	}
	return nil
}

// SetPasswordAndRevokeSessions writes the new hash and kills every outstanding
// refresh token in the same transaction — a half-applied reset would leave the
// account both re-passworded and still open to old sessions.
func (r *Repo) SetPasswordAndRevokeSessions(ctx context.Context, userID, passwordHash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin set-password tx: %w", err)
	}
	defer tx.Rollback(ctx) // noop after commit

	if _, err := tx.Exec(ctx,
		`UPDATE users SET password_hash = $2, email_verified_at = coalesce(email_verified_at, now()) WHERE id = $1`, userID, passwordHash); err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = now()
		  WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return fmt.Errorf("revoke sessions after reset: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit set-password tx: %w", err)
	}
	return nil
}
