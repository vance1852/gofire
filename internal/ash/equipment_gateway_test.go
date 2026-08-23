package ash

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vance1852/gofire/internal/repository"
)

func TestHTTPStabilizerCarriesContextAndIdempotency(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/plant/v1/stabilization/runs" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer equipment-secret" || r.Header.Get("Idempotency-Key") != "ash-stabilization:41:2" {
			t.Fatalf("authorization=%q idempotency=%q", r.Header.Get("Authorization"), r.Header.Get("Idempotency-Key"))
		}
		var body struct {
			LotID   int64 `json:"lot_id"`
			Attempt int   `json:"attempt"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.LotID != 41 || body.Attempt != 2 {
			t.Fatalf("body=%#v", body)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	gateway := HTTPStabilizer{Client: server.Client(), BaseURL: server.URL + "/plant", Token: "equipment-secret"}
	if err := gateway.Stabilize(context.Background(), 41, 2); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPStabilizerClassifiesRemoteFailures(t *testing.T) {
	for _, test := range []struct {
		name      string
		status    int
		permanent bool
	}{
		{name: "unprocessable command", status: http.StatusUnprocessableEntity, permanent: true},
		{name: "rate limited", status: http.StatusTooManyRequests},
		{name: "gateway outage", status: http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
			}))
			defer server.Close()
			err := (HTTPStabilizer{Client: server.Client(), BaseURL: server.URL, Token: "secret"}).Stabilize(context.Background(), 7, 1)
			if err == nil || repository.IsPermanent(err) != test.permanent {
				t.Fatalf("error=%v permanent=%v", err, repository.IsPermanent(err))
			}
		})
	}
}

func TestHTTPStabilizerStopsCanceledRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- (HTTPStabilizer{Client: server.Client(), BaseURL: server.URL, Token: "secret"}).Stabilize(ctx, 8, 1)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("gateway request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled gateway request did not stop")
	}
}
