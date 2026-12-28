package auth_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/auth"
	"github.com/felipecaninnovaes/legarr/internal/sqlite"
)

const password = "correct horse"

var (
	ctx = context.Background()
	ip1 = netip.MustParseAddr("192.168.0.10")
	ip2 = netip.MustParseAddr("192.168.0.11")
)

type fixture struct {
	*auth.Service
	store *sqlite.Store
	now   time.Time
	logs  bytes.Buffer
}

func newService(t *testing.T) *fixture {
	t.Helper()
	t.Cleanup(auth.LowerCost(1))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{store: st, now: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
	f.Service = auth.New(st, slog.New(slog.NewTextHandler(&f.logs, nil)))
	f.SetNow(func() time.Time { return f.now })
	return f
}

// withAccount is newService after the setup, and the token of its session.
func withAccount(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newService(t)
	token, err := f.Setup(ctx, "ana", password)
	if err != nil {
		t.Fatal(err)
	}
	return f, token
}

func (f *fixture) login(t *testing.T, password string) string {
	t.Helper()
	token, err := f.Login(ctx, ip1, "ana", password)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (f *fixture) wantOpen(t *testing.T, token string, want bool) {
	t.Helper()
	if ok, _, err := f.Authenticate(ctx, token); ok != want || err != nil {
		t.Errorf("session open = %v, %v; want %v", ok, err, want)
	}
}

func ptr(s string) *string { return &s }

// CA7
func TestSetupInvalid(t *testing.T) {
	f := newService(t)
	for _, tt := range []struct{ name, username, password string }{
		{"empty username", "", password},
		{"long username", strings.Repeat("a", 65), password},
		{"leading space", " ana", password},
		{"trailing space", "ana\t", password},
		{"short password", "ana", "1234567"},
		{"long password", "ana", strings.Repeat("a", 129)},
	} {
		if token, err := f.Setup(ctx, tt.username, tt.password); !errors.Is(err, auth.ErrInvalid) || token != "" {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
	if _, found, err := f.Username(ctx); found || err != nil {
		t.Fatalf("account = %v, %v", found, err)
	}
	// Lengths count characters, not bytes.
	token, err := f.Setup(ctx, strings.Repeat("ã", 64), strings.Repeat("ç", 128))
	if err != nil {
		t.Fatal(err)
	}
	f.wantOpen(t, token, true)
}

// CA9
func TestSetupRace(t *testing.T) {
	f := newService(t)
	var mu sync.Mutex
	var winners []string
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			name := string(rune('a' + i))
			_, err := f.Setup(ctx, name, password)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				winners = append(winners, name)
			} else if !errors.Is(err, auth.ErrAccountExists) {
				t.Errorf("setup: %v", err)
			}
		})
	}
	wg.Wait()
	name, _, err := f.Username(ctx)
	if err != nil || len(winners) != 1 || name != winners[0] {
		t.Errorf("winners = %v, account = %q, %v", winners, name, err)
	}
}

// CA11: the slow check also runs for an unknown username.
func TestLoginSameCost(t *testing.T) {
	f, _ := withAccount(t)
	checks := 0
	f.OnCheck(func() { checks++ })
	for _, c := range [][2]string{{"bia", password}, {"ana", "wrong password"}, {"Ana", password}} {
		token, err := f.Login(ctx, ip1, c[0], c[1])
		if !errors.Is(err, auth.ErrBadCredentials) || token != "" {
			t.Errorf("login %v: %v", c, err)
		}
	}
	if checks != 3 {
		t.Errorf("%d password checks, want 3", checks)
	}
}

func TestLoginWithoutAccount(t *testing.T) {
	f := newService(t)
	if _, err := f.Login(ctx, ip1, "", ""); !errors.Is(err, auth.ErrBadCredentials) {
		t.Errorf("err = %v", err)
	}
}

// CA12
func TestSessionExpiry(t *testing.T) {
	const day = 24 * time.Hour
	f, token := withAccount(t)
	idle := f.login(t, password)
	start := f.now

	// The UI polls every few seconds; only one call per hour renews.
	for _, tt := range []struct {
		after   time.Duration
		renewed bool
	}{{5 * time.Second, false}, {59 * time.Minute, false}, {time.Hour, true}, {time.Hour + 5*time.Second, false}, {29 * day, true}, {58 * day, true}} {
		f.now = start.Add(tt.after)
		if ok, renewed, err := f.Authenticate(ctx, token); !ok || renewed != tt.renewed || err != nil {
			t.Errorf("after %v: ok = %v, renewed = %v, %v; want renewed %v", tt.after, ok, renewed, err, tt.renewed)
		}
	}
	f.now = start.Add(30*day + time.Second)
	f.wantOpen(t, idle, false)

	f.now = start.Add(-day) // the clock was set back
	f.wantOpen(t, token, true)
	f.now = start.Add(29*day + time.Hour)
	f.wantOpen(t, token, false)
}

// CA14
func TestLogout(t *testing.T) {
	f, a := withAccount(t)
	b := f.login(t, password)
	if err := f.Logout(ctx, a); err != nil {
		t.Fatal(err)
	}
	f.wantOpen(t, a, false)
	f.wantOpen(t, b, true)
	c := f.login(t, password)
	if err := f.LogoutAll(ctx); err != nil {
		t.Fatal(err)
	}
	f.wantOpen(t, b, false)
	f.wantOpen(t, c, false)
	f.wantOpen(t, "", false)
}

// CA15, CA16
func TestLoginLimit(t *testing.T) {
	f, token := withAccount(t)
	for range 4 {
		if _, err := f.Login(ctx, ip1, "typed-name", "typed-password"); !errors.Is(err, auth.ErrBadCredentials) {
			t.Fatalf("err = %v", err)
		}
	}
	// The current password of an account change counts too.
	if err := f.ChangeAccount(ctx, ip1, token, "typed-password", auth.Change{Username: ptr("bia")}); !errors.Is(err, auth.ErrBadCredentials) {
		t.Fatalf("err = %v", err)
	}
	f.now = f.now.Add(20 * time.Second)
	var limited *auth.RateLimitError
	if _, err := f.Login(ctx, ip1, "ana", password); !errors.As(err, &limited) || limited.Wait != 40*time.Second {
		t.Errorf("sixth attempt: %v", err)
	}
	if err := f.ChangeAccount(ctx, ip1, token, password, auth.Change{Username: ptr("bia")}); !errors.As(err, &limited) {
		t.Errorf("change: %v", err)
	}
	if _, err := f.Login(ctx, ip2, "ana", password); err != nil {
		t.Errorf("another IP: %v", err)
	}
	f.now = f.now.Add(40 * time.Second)
	f.login(t, password)

	logs := f.logs.String()
	for line, want := range map[string]int{
		`msg="login failed" ip=192.168.0.10 reason=bad_credentials`:          4,
		`msg="login failed" ip=192.168.0.10 reason=rate_limited`:             1,
		`msg="account change failed" ip=192.168.0.10 reason=bad_credentials`: 1,
		`msg="account change failed" ip=192.168.0.10 reason=rate_limited`:    1,
	} {
		if got := strings.Count(logs, line+"\n"); got != want {
			t.Errorf("%d lines %q, want %d", got, line, want)
		}
	}
	if strings.Contains(logs, "typed") || strings.Contains(logs, password) {
		t.Errorf("the log has what was typed:\n%s", logs)
	}
}

// CA17
func TestChangeAccount(t *testing.T) {
	const newPassword = "battery staple"
	f, a := withAccount(t)
	b := f.login(t, password)

	if err := f.ChangeAccount(ctx, ip1, a, "wrong password", auth.Change{Password: ptr(newPassword)}); !errors.Is(err, auth.ErrBadCredentials) {
		t.Fatalf("err = %v", err)
	}
	for _, c := range []auth.Change{{}, {Username: ptr("")}, {Username: ptr("bia"), Password: ptr("short")}} {
		if err := f.ChangeAccount(ctx, ip1, a, password, c); !errors.Is(err, auth.ErrInvalid) {
			t.Errorf("%+v: err = %v", c, err)
		}
	}
	f.wantOpen(t, b, true)
	c := f.login(t, password) // nothing changed

	if err := f.ChangeAccount(ctx, ip1, a, password, auth.Change{Password: ptr(newPassword)}); err != nil {
		t.Fatal(err)
	}
	f.wantOpen(t, a, true)
	f.wantOpen(t, b, false)
	f.wantOpen(t, c, false)
	if _, err := f.Login(ctx, ip1, "ana", password); !errors.Is(err, auth.ErrBadCredentials) {
		t.Errorf("old password: %v", err)
	}
	b = f.login(t, newPassword)

	// Only the username: the password stays, the other sessions still end.
	if err := f.ChangeAccount(ctx, ip1, a, newPassword, auth.Change{Username: ptr("bia")}); err != nil {
		t.Fatal(err)
	}
	f.wantOpen(t, a, true)
	f.wantOpen(t, b, false)
	if _, err := f.Login(ctx, ip1, "bia", newPassword); err != nil {
		t.Errorf("new username: %v", err)
	}
}

// A login that checked the old password while it changed gets no session.
func TestChangeDuringLogin(t *testing.T) {
	f, a := withAccount(t)
	changing := false
	f.OnCheck(func() {
		if changing {
			return // the check of ChangeAccount itself
		}
		changing = true
		if err := f.ChangeAccount(ctx, ip2, a, password, auth.Change{Password: ptr("battery staple")}); err != nil {
			t.Error(err)
		}
	})
	if token, err := f.Login(ctx, ip1, "ana", password); !errors.Is(err, auth.ErrBadCredentials) || token != "" {
		t.Errorf("err = %v", err)
	}
}

// CA18
func TestRenewKey(t *testing.T) {
	f := newService(t)
	if ok, err := f.CheckAPIKey(ctx, ""); ok || err != nil {
		t.Errorf("no key yet: %v, %v", ok, err)
	}
	token, err := f.Setup(ctx, "ana", password)
	if err != nil {
		t.Fatal(err)
	}
	old, err := f.APIKey(ctx)
	if err != nil || len(old) < 26 { // 26 base32 characters are 130 bits
		t.Fatalf("key = %q, %v", old, err)
	}
	renewed, err := f.RenewAPIKey(ctx)
	if err != nil || renewed == old {
		t.Fatalf("renewed = %q, %v", renewed, err)
	}
	for key, want := range map[string]bool{old: false, renewed: true, "": false, renewed + "x": false} {
		if ok, err := f.CheckAPIKey(ctx, key); ok != want || err != nil {
			t.Errorf("key %q = %v, %v; want %v", key, ok, err, want)
		}
	}
	f.wantOpen(t, token, true)
}

// brokenWrites reads from the store but cannot write.
type brokenWrites struct{ auth.Store }

var errDisk = errors.New("disk full")

func (brokenWrites) CreateAccount(context.Context, auth.Account, auth.Session, string) error {
	return errDisk
}
func (brokenWrites) CreateSession(context.Context, auth.Session, string, time.Time) (bool, error) {
	return false, errDisk
}
func (brokenWrites) TouchSession(context.Context, auth.Session) error { return errDisk }
func (brokenWrites) SetAPIKey(context.Context, string) error          { return errDisk }

func TestStoreFailure(t *testing.T) {
	empty := newService(t)
	if token, err := auth.New(brokenWrites{empty.store}, slog.New(slog.DiscardHandler)).Setup(ctx, "ana", password); !errors.Is(err, errDisk) || token != "" {
		t.Errorf("setup: %v", err)
	}

	f, token := withAccount(t)
	broken := auth.New(brokenWrites{f.store}, slog.New(slog.DiscardHandler))
	broken.SetNow(func() time.Time { return f.now.Add(2 * time.Hour) })
	if token, err := broken.Login(ctx, ip1, "ana", password); !errors.Is(err, errDisk) || token != "" {
		t.Errorf("login: %v", err)
	}
	if key, err := broken.RenewAPIKey(ctx); !errors.Is(err, errDisk) || key != "" {
		t.Errorf("renew key: %v", err)
	}
	// A valid session works even if its last use cannot be saved.
	if ok, renewed, err := broken.Authenticate(ctx, token); !ok || renewed || err != nil {
		t.Errorf("authenticate = %v, %v, %v", ok, renewed, err)
	}
	// Without reading there is no way in.
	_ = f.store.Close()
	if ok, _, err := f.Authenticate(ctx, token); ok || err == nil {
		t.Errorf("authenticate without a database = %v, %v", ok, err)
	}
	if ok, err := f.CheckAPIKey(ctx, "x"); ok || err == nil {
		t.Errorf("key without a database = %v, %v", ok, err)
	}
}
