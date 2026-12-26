package telegram

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

// A network failure must not put the bot token (part of every Bot API URL)
// into the error text, which ends up in the daemon log.
func TestTransportErrorsDoNotLeakToken(t *testing.T) {
	const token = "123456:SECRET-token"
	c := New(token, 5)
	c.HTTP = &http.Client{Transport: failingTransport{errors.New("dial tcp: lookup api.telegram.org: no such host")}}

	_, _, err := c.GetUpdates(context.Background(), 0, 1)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("token leaked in getUpdates error: %v", err)
	}
	if !strings.Contains(err.Error(), "no such host") {
		t.Fatalf("underlying cause lost: %v", err)
	}

	_, err = c.Download(context.Background(), "voice/file_1.oga")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("token leaked in download error: %v", err)
	}
}

// pollTelegram relies on errors.Is(err, context.Canceled) to shut down
// quietly; redaction must keep the error chain intact.
func TestRedactedErrorKeepsCause(t *testing.T) {
	c := New("123456:SECRET-token", 5)
	c.HTTP = &http.Client{Transport: failingTransport{context.Canceled}}
	_, _, err := c.GetUpdates(context.Background(), 0, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false for %v", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("token leaked: %v", err)
	}
}
