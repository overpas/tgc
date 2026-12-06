package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	pollSeconds   = 30
	pollGrace     = 15 * time.Second
	callTimeout   = 30 * time.Second
	firstBackoff  = time.Second
	maxBackoff    = 30 * time.Second
	backoffFactor = 2
)

var (
	ErrChatGone     = errors.New("the chat of the topic is gone or the bot is not in it")
	ErrTokenRefused = errors.New(
		"telegram refuses the bot token. Check the bot in BotFather, then run tgc setup again",
	)
	ErrUpdatesTaken = errors.New(
		"another program reads the updates of this bot. Stop it, then run tgc again",
	)
)

type APIError struct {
	Code        int
	Description string
}

func (e *APIError) Is(target error) bool {
	description := strings.ToLower(e.Description)

	switch target {
	case ErrChatGone:
		return e.Code == http.StatusBadRequest && strings.Contains(description, "chat not found") ||
			e.Code == http.StatusForbidden && (strings.Contains(description, "bot was kicked") ||
				strings.Contains(description, "bot is not a member"))
	case ErrTokenRefused:
		return e.Code == http.StatusUnauthorized
	case ErrUpdatesTaken:
		return e.Code == http.StatusConflict
	}

	return false
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram answered %d: %s", e.Code, e.Description)
}

type Client struct {
	base    string
	token   string
	ownerID int64
	offset  int64
	notify  func(message string)
}

func New(base, token string, ownerID int64, notify func(message string)) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"), token: token, ownerID: ownerID, offset: 0, notify: notify,
	}
}

func (c *Client) call(
	ctx context.Context, method string, params map[string]any,
) (wire.Node, error) {
	return c.request(ctx, method, params, callTimeout)
}

func (c *Client) request(
	ctx context.Context,
	method string,
	params map[string]any,
	timeout time.Duration,
) (wire.Node, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return wire.Node{}, fmt.Errorf("encode %s: %w", method, err)
	}

	backoff := firstBackoff

	for {
		result, wait, err := c.once(ctx, method, body, timeout)
		if wait <= 0 {
			return result, err
		}

		if err != nil && c.notify != nil {
			c.notify(fmt.Sprintf("Telegram cannot be reached: %v. tgc tries again.", err))
		}

		if err != nil {
			wait = backoff
			backoff = min(backoff*backoffFactor, maxBackoff)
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
		failure := fmt.Errorf("call %s: %w", method, c.hide(err))

		return wire.Node{}, c.transportWait(ctx), failure
	}

	defer func() { _ = response.Body.Close() }()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		failure := fmt.Errorf("read %s: %w", method, c.hide(err))

		return wire.Node{}, c.transportWait(ctx), failure
	}

	node, err := wire.Parse(data)
	if err != nil {
		wait := time.Duration(0)
		if response.StatusCode >= http.StatusInternalServerError {
			wait = c.transportWait(ctx)
		}

		return wire.Node{}, wait, fmt.Errorf("read %s: answer %d: %w", method, response.StatusCode, err)
	}

	if node.Key("ok").Bool() {
		return node.Key("result"), 0, nil
	}

	code := int(node.Key("error_code").Int())
	description := node.Key("description").Text()

	switch {
	case code == http.StatusTooManyRequests:
		retry := time.Duration(node.Path("parameters", "retry_after").Int()) * time.Second

		return wire.Node{}, max(retry, time.Second), nil
	case code >= http.StatusInternalServerError && ctx.Err() == nil:
		return wire.Node{}, firstBackoff, &APIError{Code: code, Description: description}
	}

	return wire.Node{}, 0, &APIError{Code: code, Description: description}
}

func (c *Client) transportWait(ctx context.Context) time.Duration {
	if ctx.Err() == nil {
		return firstBackoff
	}

	return 0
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
