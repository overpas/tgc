package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	downloadTimeout = 5 * time.Minute
	tooBigPhrase    = "file is too big"
)

var ErrFileTooLarge = errors.New("the file is larger than the limit")

func (c *Client) Download(
	ctx context.Context, fileID string, limit int64, destination io.Writer,
) error {
	found, err := c.call(ctx, "getFile", map[string]any{"file_id": fileID})
	if refusedWith(err, tooBigPhrase) {
		return ErrFileTooLarge
	}

	if err != nil {
		return err
	}

	path := found.Key("file_path").Text()
	if path == "" {
		return fmt.Errorf("telegram gave no path for the file: %w", errNotBotAPI)
	}

	if found.Key("file_size").Int() > limit {
		return ErrFileTooLarge
	}

	return c.fetch(ctx, path, limit, destination)
}

func (c *Client) fetch(
	ctx context.Context, path string, limit int64, destination io.Writer,
) error {
	callCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(
		callCtx, http.MethodGet, c.base+"/file/bot"+c.token+"/"+path, http.NoBody,
	)
	if err != nil {
		return fmt.Errorf("build the download: %w", c.hide(err))
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("download the file: %w", c.hide(err))
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download the file: %w", &apiError{
			code: response.StatusCode, description: "the file download failed",
		})
	}

	copied, err := io.Copy(destination, io.LimitReader(response.Body, limit+1))
	if err != nil {
		return fmt.Errorf("read the file: %w", c.hide(err))
	}

	if copied > limit {
		return ErrFileTooLarge
	}

	return nil
}
