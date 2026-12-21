package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/piheta/sept/internal/proto"
)

var (
	// ErrGone means the node doesn't have a piece, and asking again won't help.
	ErrGone    = errors.New("the node doesn't have this file any more")
	errTooOld  = errors.New("this server's node is too old for files and has to be updated")
	errRefused = errors.New("the node won't take it")
	retryAfter = time.Second
)

const (
	tries        = 5
	pieceTimeout = 2 * time.Minute
)

// Has returns ErrGone if the node doesn't have a piece.
func (c *Conn) Has(ctx context.Context, room, id string) error {
	_, err := c.retry(ctx, http.MethodHead, room, id, nil)
	return err
}

// Put, Get and Delete move one sealed piece of a file. They keep trying for a
// while, as a connection that breaks is usually back soon.
func (c *Conn) Put(ctx context.Context, room string, piece []byte) error {
	_, err := c.retry(ctx, http.MethodPut, room, proto.PieceID(piece), piece)
	return err
}

func (c *Conn) Get(ctx context.Context, room, id string) ([]byte, error) {
	return c.retry(ctx, http.MethodGet, room, id, nil)
}

func (c *Conn) Delete(ctx context.Context, room, id string) error {
	_, err := c.retry(ctx, http.MethodDelete, room, id, nil)
	return err
}

func (c *Conn) retry(ctx context.Context, method, room, id string, body []byte) (data []byte, err error) {
	wait := retryAfter
	for range tries {
		if data, err = c.request(ctx, method, room, id, body); err == nil || errors.Is(err, ErrGone) || errors.Is(err, errTooOld) || errors.Is(err, errRefused) {
			return data, err
		}
		select {
		case <-time.After(wait):
			wait *= 2
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return nil, err
}

func (c *Conn) request(ctx context.Context, method, room, id string, body []byte) ([]byte, error) {
	c.mu.Lock()
	online, ticket := c.out != nil, c.ticket
	c.mu.Unlock()
	if !online {
		return nil, ErrOffline
	}
	if ticket == "" {
		return nil, errTooOld
	}
	ctx, cancel := context.WithTimeout(ctx, pieceTimeout)
	defer cancel()
	_, _, base, web := route(c.Address)
	req, err := http.NewRequestWithContext(ctx, method, base+"/files/"+room+"/"+id, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+ticket)
	res, err := web.Do(req)
	if err != nil {
		return nil, fmt.Errorf("can't reach the node: %s", cause(err))
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, proto.MaxPiece+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("the connection broke: %s", cause(err))
	case res.StatusCode == http.StatusNotFound:
		return nil, ErrGone
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%w: %.100s", errRefused, strings.TrimSpace(string(data)))
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the node answered: %.100s", strings.TrimSpace(string(data)))
	}
	return data, nil
}
