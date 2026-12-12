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
	defaultAPIBase = "https://api.telegram.org"
	pollSeconds    = 30
	pollGrace      = 15 * time.Second
	callTimeout    = 30 * time.Second
	firstBackoff   = time.Second
	maxBackoff     = 30 * time.Second
	backoffFactor  = 2
)

var (
	ErrChatGone     = errors.New("the chat of the topic is gone or the bot is not in it")
	ErrTopicGone    = errors.New("the topic is gone")
	ErrProbePosted  = errors.New("the probe of a topic posted a message")
	ErrTokenRefused = errors.New("telegram refuses the bot token")
	ErrUpdatesTaken = errors.New("another client reads the updates of this bot")
)

type apiError struct {
	code        int
	description string
}

func (e *apiError) Is(target error) bool {
	description := strings.ToLower(e.description)

	switch target {
	case ErrChatGone:
		return e.code == http.StatusBadRequest && strings.Contains(description, "chat not found") ||
			e.code == http.StatusForbidden && (strings.Contains(description, "bot was kicked") ||
				strings.Contains(description, "bot is not a member"))
	case ErrTopicGone:
		return e.code == http.StatusBadRequest &&
			(strings.Contains(description, "message thread not found") ||
				strings.Contains(description, "topic_id_invalid"))
	case ErrTokenRefused:
		return e.code == http.StatusUnauthorized
	case ErrUpdatesTaken:
		return e.code == http.StatusConflict
	}

	return false
}

func (e *apiError) Error() string {
	return fmt.Sprintf("telegram answered %d: %s", e.code, e.description)
}

type tooManyError struct {
	wait time.Duration
}

func (e *tooManyError) Error() string {
	return fmt.Sprintf("telegram asks to wait %v", e.wait)
}

var errNotBotAPI = errors.New("the answer is not a Bot API answer")

type retryKind int

const (
	retryNone retryKind = iota
	retryAfter
	retryBackoff
)

type retryPolicy int

const (
	retryTransient retryPolicy = iota
	retryUntilFatal
	retryNoDuplicate
	retryQueued
	retryQueuedNoDuplicate
)

func retryFor(result attempt, policy retryPolicy) retryKind {
	switch policy {
	case retryUntilFatal:
		if result.err == nil {
			return result.retry
		}

		if errors.Is(result.err, ErrTokenRefused) || errors.Is(result.err, ErrUpdatesTaken) {
			return retryNone
		}

		return retryBackoff
	case retryNoDuplicate:
		var hidden *hiddenError

		if errors.As(result.err, &hidden) && hidden.timedOut {
			return retryNone
		}
	case retryQueued:
		if result.retry == retryAfter {
			return retryNone
		}
	case retryQueuedNoDuplicate:
		var hidden *hiddenError

		if result.retry == retryAfter || errors.As(result.err, &hidden) && hidden.timedOut {
			return retryNone
		}
	case retryTransient:
	}

	return result.retry
}

type attempt struct {
	node  wire.Node
	err   error
	retry retryKind
	wait  time.Duration
}

func finished(node wire.Node, err error) attempt {
	return attempt{node: node, err: err, retry: retryNone, wait: 0}
}

func transportFailure(err error) attempt {
	return attempt{node: wire.Node{}, err: err, retry: retryBackoff, wait: 0}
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
	return c.request(ctx, method, params, callTimeout, retryTransient)
}

func (c *Client) request(
	ctx context.Context,
	method string,
	params map[string]any,
	timeout time.Duration,
	policy retryPolicy,
) (wire.Node, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return wire.Node{}, fmt.Errorf("encode %s: %w", method, err)
	}

	return c.send(ctx, method, payload{body: body, contentType: "application/json"}, timeout, policy)
}

type payload struct {
	body        []byte
	contentType string
}

func (c *Client) send(
	ctx context.Context,
	method string,
	data payload,
	timeout time.Duration,
	policy retryPolicy,
) (wire.Node, error) {
	backoff := firstBackoff

	for {
		result := c.once(ctx, method, data, timeout)

		if ctx.Err() != nil && result.retry != retryNone {
			return wire.Node{}, fmt.Errorf("call %s: %w", method, ctx.Err())
		}

		kind := retryFor(result, policy)

		if kind == retryNone {
			if result.retry == retryAfter {
				return wire.Node{}, &tooManyError{wait: result.wait}
			}

			return result.node, result.err
		}

		wait := result.wait

		if kind == retryBackoff {
			if c.notify != nil {
				c.notify(fmt.Sprintf("Telegram cannot be reached: %v. tgc tries again.", result.err))
			}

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
	ctx context.Context, method string, outgoing payload, timeout time.Duration,
) attempt {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	address := c.base + "/bot" + c.token + "/" + method

	request, err := http.NewRequestWithContext(
		callCtx, http.MethodPost, address, bytes.NewReader(outgoing.body),
	)
	if err != nil {
		return finished(wire.Node{}, fmt.Errorf("build %s: %w", method, c.hide(err)))
	}

	request.Header.Set("Content-Type", outgoing.contentType)

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return transportFailure(fmt.Errorf("call %s: %w", method, c.hide(err)))
	}

	defer func() { _ = response.Body.Close() }()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		return transportFailure(fmt.Errorf("read %s: %w", method, c.hide(err)))
	}

	node, err := wire.Parse(data)
	if err != nil || !node.Key("ok").Exists() {
		return transportFailure(
			fmt.Errorf("read %s: status %d: %w", method, response.StatusCode, errNotBotAPI),
		)
	}

	if node.Key("ok").Bool() {
		return finished(node.Key("result"), nil)
	}

	code := int(node.Key("error_code").Int())
	failure := &apiError{code: code, description: node.Key("description").Text()}

	switch {
	case code == http.StatusTooManyRequests:
		retry := time.Duration(node.Path("parameters", "retry_after").Int()) * time.Second

		return attempt{node: wire.Node{}, err: nil, retry: retryAfter, wait: max(retry, time.Second)}
	case code >= http.StatusInternalServerError:
		return transportFailure(failure)
	}

	return finished(wire.Node{}, failure)
}

type hiddenError struct {
	message  string
	timedOut bool
}

func (e *hiddenError) Error() string {
	return e.message
}

func (c *Client) hide(err error) error {
	return &hiddenError{
		message:  strings.ReplaceAll(err.Error(), c.token, "<token>"),
		timedOut: errors.Is(err, context.DeadlineExceeded),
	}
}
