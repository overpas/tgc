package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	pollSeconds     = 30
	pollGrace       = 15 * time.Second
	callTimeout     = 30 * time.Second
	tooManyRequests = 429
)

type APIError struct {
	Code        int
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram answered %d: %s", e.Code, e.Description)
}

type Client struct {
	base    string
	token   string
	ownerID int64
	offset  int64
}

func New(base, token string, ownerID int64) *Client {
	return &Client{base: strings.TrimRight(base, "/"), token: token, ownerID: ownerID, offset: 0}
}

type User struct {
	ID       int64
	UserName string
}

func (c *Client) Me(ctx context.Context) (User, error) {
	node, err := c.call(ctx, "getMe", map[string]any{}, callTimeout)
	if err != nil {
		return User{}, err
	}

	return User{ID: node.Key("id").Int(), UserName: node.Key("username").Text()}, nil
}

func (c *Client) call(
	ctx context.Context, method string, params map[string]any, timeout time.Duration,
) (wire.Node, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return wire.Node{}, fmt.Errorf("encode %s: %w", method, err)
	}

	for {
		node, wait, err := c.once(ctx, method, body, timeout)
		if wait <= 0 {
			return node, err
		}

		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return wire.Node{}, fmt.Errorf("wait to call %s: %w", method, ctx.Err())
		}
	}
}

func (c *Client) once(
	ctx context.Context, method string, body []byte, timeout time.Duration,
) (wire.Node, time.Duration, error) {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	address := c.base + "/bot" + c.token + "/" + method

	request, err := http.NewRequestWithContext(
		callCtx, http.MethodPost, address, bytes.NewReader(body),
	)
	if err != nil {
		return wire.Node{}, 0, fmt.Errorf("build %s: %w", method, c.hide(err))
	}

	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return wire.Node{}, 0, fmt.Errorf("call %s: %w", method, c.hide(err))
	}

	defer func() { _ = response.Body.Close() }()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		return wire.Node{}, 0, fmt.Errorf("read %s: %w", method, c.hide(err))
	}

	node, err := wire.Parse(data)
	if err != nil {
		return wire.Node{}, 0, fmt.Errorf("read %s: %w", method, err)
	}

	if node.Key("ok").Bool() {
		return node.Key("result"), 0, nil
	}

	code := int(node.Key("error_code").Int())
	if code == tooManyRequests {
		retry := time.Duration(node.Path("parameters", "retry_after").Int()) * time.Second

		return wire.Node{}, max(retry, time.Second), nil
	}

	return wire.Node{}, 0, &APIError{Code: code, Description: node.Key("description").Text()}
}

type hiddenError struct {
	message string
}

func (e *hiddenError) Error() string {
	return e.message
}

func (c *Client) hide(err error) error {
	return &hiddenError{message: strings.ReplaceAll(err.Error(), c.token, "<token>")}
}
