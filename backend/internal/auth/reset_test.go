package auth

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"
)

// captureSender stands in for the mail provider so a test can read the code the
// user would have received. A channel, not a field: the service sends off the
// request path, so the test must wait for the send.
type captureSender struct{ sent chan string }

func newCaptureSender() *captureSender { return &captureSender{sent: make(chan string, 8)} }

func (c *captureSender) Send(_ context.Context, _, _, html string) error {
	c.sent <- html
	return nil
}

var codeRe = regexp.MustCompile(`\b(\d{6})\b`)

func (c *captureSender) code(t *testing.T) string {
	t.Helper()
	select {
	case html := <-c.sent:
		m := codeRe.FindStringSubmatch(html)
		if m == nil {
			t.Fatalf("no 6-digit code in email body: %q", html)
		}
		return m[1]
	case <-time.After(2 * time.Second):
		t.Fatal("no reset email was sent")
		return ""
	}
}

// quiet fails if an email arrives within a short grace period.
func (c *captureSender) quiet(t *testing.T, why string) {
	t.Helper()
	select {
	case html := <-c.sent:
		t.Fatalf("%s, but an email was sent: %q", why, html)
	case <-time.After(200 * time.Millisecond):
	}
}

// The whole reset contract in one pass: an unknown address is silent, a wrong
// code is refused, the right code works once, the old password stops working,
// and pre-reset refresh tokens are dead.
func TestPasswordReset(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()
	sender := newCaptureSender()
	svc.mail = sender
	ctx := context.Background()

	sess, err := svc.Register(ctx, "reset@example.com", "original-password", "IDR")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	signupCode := sender.code(t)
	if _, err := svc.ResetPassword(ctx, "reset@example.com", signupCode, "new-password-1"); !errors.Is(err, ErrInvalidResetCode) {
		t.Fatalf("a sign-up code must not reset a password, got %v", err)
	}

	// Unknown address: no error, and nothing sent.
	if err := svc.RequestPasswordReset(ctx, "nobody@example.com"); err != nil {
		t.Fatalf("forgot for unknown email should be silent, got %v", err)
	}
	sender.quiet(t, "the address is unregistered")

	if err := svc.RequestPasswordReset(ctx, "reset@example.com"); err != nil {
		t.Fatalf("forgot: %v", err)
	}
	code := sender.code(t)

	// Re-asking immediately is throttled: still no error (that would be an
	// oracle), but no second email and the first code stays live.
	if err := svc.RequestPasswordReset(ctx, "reset@example.com"); err != nil {
		t.Fatalf("throttled forgot should still be silent, got %v", err)
	}
	sender.quiet(t, "a code was issued moments ago")

	if _, err := svc.ResetPassword(ctx, "reset@example.com", "000000", "new-password-1"); !errors.Is(err, ErrInvalidResetCode) {
		t.Fatalf("wrong code should be ErrInvalidResetCode, got %v", err)
	}
	if _, err := svc.ResetPassword(ctx, "reset@example.com", code, "short"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short password should be ErrInvalidInput, got %v", err)
	}

	if _, err := svc.ResetPassword(ctx, "reset@example.com", code, "new-password-1"); err != nil {
		t.Fatalf("reset with the right code: %v", err)
	}
	// Single use.
	if _, err := svc.ResetPassword(ctx, "reset@example.com", code, "new-password-2"); !errors.Is(err, ErrInvalidResetCode) {
		t.Fatalf("replayed code should be refused, got %v", err)
	}

	if _, err := svc.Login(ctx, "reset@example.com", "original-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("the old password still works after a reset")
	}
	if _, err := svc.Login(ctx, "reset@example.com", "new-password-1"); err != nil {
		t.Fatalf("login with the new password: %v", err)
	}
	// A reset is the remedy for a compromise; sessions from before it must die.
	if _, err := svc.Refresh(ctx, sess.RefreshToken); err == nil {
		t.Fatal("a refresh token issued before the reset still rotates")
	}
}

// Guessing is bounded: the request is burned once the ceiling is hit, so the
// correct code stops working too.
func TestPasswordResetAttemptCeiling(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()
	sender := newCaptureSender()
	svc.mail = sender
	ctx := context.Background()

	if _, err := svc.Register(ctx, "brute@example.com", "original-password", "IDR"); err != nil {
		t.Fatalf("register: %v", err)
	}
	sender.code(t) // the sign-up verification email
	if err := svc.RequestPasswordReset(ctx, "brute@example.com"); err != nil {
		t.Fatalf("forgot: %v", err)
	}
	code := sender.code(t)

	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	for i := 0; i < resetMaxAttempts; i++ {
		if _, err := svc.ResetPassword(ctx, "brute@example.com", wrong, "new-password-1"); !errors.Is(err, ErrInvalidResetCode) {
			t.Fatalf("attempt %d: want ErrInvalidResetCode, got %v", i, err)
		}
	}
	if _, err := svc.ResetPassword(ctx, "brute@example.com", code, "new-password-1"); !errors.Is(err, ErrInvalidResetCode) {
		t.Fatalf("the request should be burned after %d wrong guesses, got %v", resetMaxAttempts, err)
	}
}

// Sign-up sends a code; until it is redeemed the account and its token say
// unverified, and a reset code can't stand in for it.
func TestEmailVerification(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()
	sender := newCaptureSender()
	svc.mail = sender
	ctx := context.Background()

	sess, err := svc.Register(ctx, "verify@example.com", "original-password", "IDR")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	code := sender.code(t)
	if sess.User.EmailVerified {
		t.Fatal("a fresh sign-up is already verified")
	}
	if c, _ := svc.jwt.Verify(sess.AccessToken); c.EmailVerified {
		t.Fatal("a fresh sign-up's token claims a verified email")
	}

	if err := svc.RequestPasswordReset(ctx, "verify@example.com"); err != nil {
		t.Fatalf("forgot: %v", err)
	}
	if err := svc.VerifyEmail(ctx, sess.User.ID, sender.code(t)); !errors.Is(err, ErrInvalidResetCode) {
		t.Fatalf("a reset code must not verify an email, got %v", err)
	}
	if err := svc.VerifyEmail(ctx, sess.User.ID, code); err != nil {
		t.Fatalf("verify: %v", err)
	}
	fresh, err := svc.Refresh(ctx, sess.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if c, _ := svc.jwt.Verify(fresh.AccessToken); !fresh.User.EmailVerified || !c.EmailVerified {
		t.Fatal("after verifying, the refreshed session is still unverified")
	}
	// Verified accounts get no more codes.
	if err := svc.ResendVerification(ctx, sess.User.ID); err != nil {
		t.Fatalf("resend: %v", err)
	}
	sender.quiet(t, "the address is already verified")
}

// Someone who registers an address they don't own must lose it when the real
// owner signs in with Google: password and sessions go, the account is verified.
func TestGoogleClaimsUnverifiedAccount(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()
	svc.mail = newCaptureSender()
	ctx := context.Background()

	squat, err := svc.Register(ctx, "owner@example.com", "squatter-password", "IDR")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	u, err := svc.repo.FindOrCreateOAuth(ctx, "google", "google-uid-1", "owner@example.com")
	if err != nil {
		t.Fatalf("oauth: %v", err)
	}
	if u.ID != squat.User.ID || !u.EmailVerified || u.PasswordHash != nil {
		t.Fatalf("google link should claim the account: %+v", u)
	}
	if _, err := svc.Login(ctx, "owner@example.com", "squatter-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("the squatter's password still works")
	}
	if _, err := svc.Refresh(ctx, squat.RefreshToken); err == nil {
		t.Fatal("the squatter's session survived")
	}
}
