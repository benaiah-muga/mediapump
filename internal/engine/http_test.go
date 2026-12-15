package engine

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestRequestErrorRedactsSignedURL(t *testing.T) {
	raw := "https://user:password@127.0.0.1:1/private/video.mp4?token=secret&expires=123"
	_, err := doRequest(context.Background(), newHTTPClient(nil), http.MethodGet, raw, nil)
	if err == nil {
		t.Fatal("expected the closed test port to fail")
	}
	message := err.Error()
	for _, forbidden := range []string{"password", "token=", "secret", "expires", "123", "?"} {
		if strings.Contains(message, forbidden) {
			t.Errorf("transport error leaked %q: %s", forbidden, message)
		}
	}
	if !strings.Contains(message, "127.0.0.1") {
		t.Errorf("sanitized transport error lost the safe host: %s", message)
	}
}
