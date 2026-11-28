package sshgw

import (
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
	"airlock/internal/coreclient"
)

func TestLoginErrorBanner(t *testing.T) {
	var be *ssh.BannerError
	err := loginError(&coreclient.APIError{Status: 403, Body: api.Error{Code: "request_pending",
		Details: map[string]any{"banner": "Airlock: your access request is waiting for an admin.\n"}}})
	if !errors.As(err, &be) || be.Message != "Airlock: your access request is waiting for an admin.\n" {
		t.Fatalf("want banner, got %#v", err)
	}
	// Wrong password / unknown user: nothing extra (no account enumeration).
	for _, e := range []error{&coreclient.APIError{Status: 401, Body: api.Error{Code: "invalid_credentials"}}, errors.New("core down")} {
		if errors.As(loginError(e), &be) {
			t.Fatalf("no banner expected for %v", e)
		}
	}
}
