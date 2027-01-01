package link

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

// gateway is the other end as backend/internal/linkgw speaks it: it accepts
// the computer and sends one HTTP request through the tunnel.
func gateway(t *testing.T, answers chan<- string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != connectPath || r.Header.Get("Authorization") != "Bearer good" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		mux, err := yamux.Client(websocket.NetConn(r.Context(), conn, websocket.MessageBinary), nil)
		if err != nil {
			return
		}
		defer mux.Close()
		client := http.Client{Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) { return mux.Open() },
		}}
		resp, err := client.Get("http://link/photos")
		if err != nil {
			t.Error(err)
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		answers <- string(body)
	}))
}

func TestRequestsReachTheLocalProgram(t *testing.T) {
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "home "+r.URL.Path)
	}))
	defer program.Close()
	answers := make(chan string, 1)
	gw := gateway(t, answers)
	defer gw.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tunnel := Tunnel{URL: gw.URL, Key: "good", Local: strings.TrimPrefix(program.URL, "http://")}
	go func() { _ = tunnel.Serve(ctx) }()
	select {
	case got := <-answers:
		if got != "home /photos" {
			t.Fatalf("got %q", got)
		}
	case <-ctx.Done():
		t.Fatal("no request came through")
	}
}

func TestARefusedKeyStopsTheProgram(t *testing.T) {
	gw := gateway(t, make(chan string, 1))
	defer gw.Close()
	retryMin, retryMax = time.Millisecond, time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := Tunnel{URL: gw.URL, Key: "old", Local: "127.0.0.1:1"}.Run(ctx)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("got %v", err)
	}
}
