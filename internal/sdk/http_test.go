package sdk

import (
	"net/http"
	"testing"

	"google.golang.org/protobuf/types/known/emptypb"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVerificationBrowserCookie(t *testing.T) {
	var sent int
	client, err := NewClient("https://example.test", Config{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent++
		if got := r.Header.Get("Cookie"); got != "__Host-ones_verify=challenge" {
			t.Errorf("unexpected verification cookie %q", got)
		}
		if r.Header.Get("X-CSRF-Token") != "" {
			t.Error("verification sent a session CSRF token")
		}
		return &http.Response{StatusCode: http.StatusNoContent, Header: http.Header{}, Body: http.NoBody}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	verify := Session(&http.Cookie{Name: "__Host-ones_verify", Value: "challenge"}, "")
	account := Session(&http.Cookie{Name: "__Host-ones_account_session", Value: "session"}, "")
	op := Operation{Method: http.MethodPost, Status: http.StatusNoContent, Credentials: 2048, ContentType: "application/json"}
	invoke := func(opts ...CallOption) error {
		return client.Invoke(t.Context(), op, &emptypb.Empty{}, &emptypb.Empty{}, opts...)
	}
	for _, path := range []string{"/open/v1/account/session:by-code", "/open/v1/account:register", "/open/v1/account/password:reset"} {
		op.Path = path
		if err := invoke(verify); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if invoke() == nil || invoke(account) == nil || invoke(verify, verify) == nil {
		t.Error("accepted missing, wrong or conflicting verification credentials")
	}
	op.Credentials = 64
	if invoke(verify) == nil || invoke(account) == nil {
		t.Error("account mutation accepted a verification cookie or omitted CSRF")
	}
	if sent != 3 {
		t.Errorf("sent %d requests, want 3", sent)
	}
}
