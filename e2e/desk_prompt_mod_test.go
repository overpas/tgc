//go:build e2e

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

const (
	promptSocketPath = tgcFolderPath + "/prompt.sock"
	phonePromptText  = "ship it"
	phoneMessageID   = 8001
)

type modPrompt struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Command string `json:"command"`
	Args    string `json:"args"`
}

type modSocket struct {
	path string
}

func (m modSocket) post(ctx context.Context, route, body string) (*http.Response, error) {
	transport := new(http.Transport)
	transport.DialContext = func(dialCtx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer

		return dialer.DialContext(dialCtx, "unix", m.path)
	}

	client := new(http.Client)
	client.Transport = transport

	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, "http://tgc"+route, strings.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf("make the request: %w", err)
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send the request: %w", err)
	}

	return response, nil
}

func (m modSocket) next(ctx context.Context, session string) (modPrompt, error) {
	var got modPrompt

	response, err := m.post(ctx, "/next", `{"session":"`+session+`"}`)
	if err != nil {
		return got, err
	}

	defer func() { _ = response.Body.Close() }()

	err = json.NewDecoder(response.Body).Decode(&got)
	if err != nil {
		return got, fmt.Errorf("read the prompt: %w", err)
	}

	return got, nil
}

func (m modSocket) send(ctx context.Context, route, body string) error {
	response, err := m.post(ctx, route, body)
	if err != nil {
		return err
	}

	err = response.Body.Close()
	if err != nil {
		return fmt.Errorf("close the answer: %w", err)
	}

	return nil
}

func (m modSocket) report(ctx context.Context, session, id string, entered bool) error {
	body := fmt.Sprintf(`{"session":%q,"id":%q,"entered":%t}`, session, id, entered)

	response, err := m.post(ctx, "/result", body)
	if err != nil {
		return err
	}

	err = response.Body.Close()
	if err != nil {
		return fmt.Errorf("close the answer: %w", err)
	}

	return nil
}

func (m modSocket) sendFile(ctx context.Context, body string) (string, error) {
	response, err := m.post(ctx, "/send-file", body)
	if err != nil {
		return "", err
	}

	var answer struct {
		Text string `json:"text"`
	}

	decodeErr := json.NewDecoder(response.Body).Decode(&answer)
	closeErr := response.Body.Close()

	if decodeErr != nil || closeErr != nil {
		return "", errors.Join(decodeErr, closeErr)
	}

	return answer.Text, nil
}
