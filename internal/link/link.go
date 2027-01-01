// Package link is the computer's end of a Dada Cloud link: it dials the
// gateway over a websocket and forwards every request that arrives through it
// to a program on this machine. Nothing listens here and no port is opened.
package link

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

// connectPath and readLimit must match the gateway (backend/internal/linkgw).
const (
	connectPath = "/_ddlink/connect"
	readLimit   = 1 << 20
)

var (
	// ErrRejected means the key no longer opens the link: it was removed,
	// switched off or its key was replaced.
	ErrRejected = errors.New("the link does not accept this key")
	// ErrBusy means another computer holds the link right now.
	ErrBusy = errors.New("another computer is connected to this link")
)

// Tunnel is one link held open towards one local address.
type Tunnel struct {
	URL   string // public address of the link
	Key   string
	Local string // host:port of the program

	// Up is called every time the computer connects.
	Up func()
}

// Serve connects once and forwards requests until the connection or ctx ends.
func (t Tunnel) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	dialCtx, dialDone := context.WithTimeout(ctx, 30*time.Second)
	defer dialDone()
	conn, resp, err := websocket.Dial(dialCtx, strings.TrimSuffix(t.URL, "/")+connectPath, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + t.Key}},
	})
	if err != nil {
		if resp != nil {
			switch resp.StatusCode {
			case http.StatusUnauthorized, http.StatusNotFound:
				return ErrRejected
			case http.StatusConflict:
				return ErrBusy
			}
			return fmt.Errorf("the gateway answered %d", resp.StatusCode)
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(readLimit)

	cfg := yamux.DefaultConfig()
	cfg.KeepAliveInterval = 20 * time.Second
	cfg.LogOutput = io.Discard
	mux, err := yamux.Server(websocket.NetConn(ctx, conn, websocket.MessageBinary), cfg)
	if err != nil {
		return err
	}
	defer mux.Close()
	if t.Up != nil {
		t.Up()
	}
	for {
		stream, err := mux.Accept()
		if err != nil {
			return fmt.Errorf("connection lost: %w", err)
		}
		go forward(stream, t.Local)
	}
}

func forward(stream net.Conn, local string) {
	defer stream.Close()
	target, err := net.DialTimeout("tcp", local, 10*time.Second)
	if err != nil {
		log.Printf("nothing answers on %s: %v", local, err)
		return
	}
	defer target.Close()
	go func() { _, _ = io.Copy(target, stream) }()
	_, _ = io.Copy(stream, target)
}

// retryMin and retryMax bound the pause between reconnects.
var (
	retryMin = time.Second
	retryMax = 30 * time.Second
)

// rejectedLimit is how many refusals in a row end the program. A link created a
// second ago may not be known to the gateway yet, so one refusal is not final.
const rejectedLimit = 5

// Run keeps the link connected until ctx ends or the link refuses the key.
func (t Tunnel) Run(ctx context.Context) error {
	pause, rejected := retryMin, 0
	up := t.Up
	t.Up = func() {
		pause, rejected = retryMin, 0
		if up != nil {
			up()
		}
	}
	for {
		err := t.Serve(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrRejected) {
			if rejected++; rejected >= rejectedLimit {
				return err
			}
		}
		log.Printf("%v; next try in %s", err, pause)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
		if pause *= 2; pause > retryMax {
			pause = retryMax
		}
	}
}
