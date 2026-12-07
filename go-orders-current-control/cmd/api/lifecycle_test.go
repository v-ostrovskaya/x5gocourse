package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestGracefulShutdownWaitsForActiveRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-release:
			_, _ = io.WriteString(w, "ok")
		case <-r.Context().Done():
		}
	})}
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, cancel, server, listener, slog.New(slog.NewTextHandler(io.Discard, nil)), 15*time.Second)
	}()
	client := &http.Client{Timeout: 5 * time.Second}
	response := make(chan struct {
		body string
		err  error
	}, 1)
	go func() {
		r, e := client.Get("http://" + listener.Addr().String())
		if e != nil {
			response <- struct {
				body string
				err  error
			}{"", e}
			return
		}
		defer r.Body.Close()
		b, e := io.ReadAll(r.Body)
		response <- struct {
			body string
			err  error
		}{string(b), e}
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	// Shutdown closes the listening socket before waiting for active handlers.
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, e := net.DialTimeout("tcp", listener.Addr().String(), 100*time.Millisecond)
		if e != nil {
			break
		}
		_ = c.Close()
		if time.Now().After(deadline) {
			t.Fatal("listener still accepts new connections")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case e := <-done:
		t.Fatalf("server exited before request completed: %v", e)
	default:
	}
	close(release)
	select {
	case r := <-response:
		if r.err != nil || r.body != "ok" {
			t.Fatalf("active response: %+v", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request did not complete")
	}
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}
