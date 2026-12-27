package speech

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

const (
	speechModelFile   = "ggml-small.bin"
	detectorModelFile = "ggml-silero-v5.1.2.bin"
	partPattern       = ".part-*"
)

var (
	errWrongModel = errors.New("the download is not the expected file")
	errRefused    = errors.New("the download was refused")
)

type model struct {
	file    string
	address string
	sum     string
	size    int64
}

type byteCounter struct {
	done   int64
	total  int64
	report func(done, total int64)
}

func (c *byteCounter) Write(data []byte) (int, error) {
	c.done += int64(len(data))
	c.report(c.done, c.total)

	return len(data), nil
}

func (e *Engine) DownloadSize() int64 {
	var total int64

	for _, wanted := range e.models {
		total += wanted.size
	}

	return total
}

func (e *Engine) ModelsPresent() bool {
	for _, wanted := range e.models {
		info, err := os.Stat(filepath.Join(e.folder, wanted.file))
		if err != nil || info.Size() != wanted.size {
			return false
		}
	}

	return true
}

func (e *Engine) RemoveModels() error {
	var failure error

	for _, wanted := range e.models {
		parts, err := filepath.Glob(filepath.Join(e.folder, wanted.file+partPattern))
		failure = errors.Join(failure, err)

		for _, path := range append(parts, filepath.Join(e.folder, wanted.file)) {
			err = os.Remove(path)
			if !errors.Is(err, os.ErrNotExist) {
				failure = errors.Join(failure, err)
			}
		}
	}

	if failure != nil {
		return fmt.Errorf("delete the speech model: %w", failure)
	}

	return nil
}

func (e *Engine) Download(ctx context.Context, report func(done, total int64)) error {
	err := os.MkdirAll(e.folder, folderMode)
	if err != nil {
		return fmt.Errorf("make the folder for voice messages: %w", err)
	}

	counter := &byteCounter{done: 0, total: e.DownloadSize(), report: report}

	for _, wanted := range e.models {
		if e.intact(wanted) {
			counter.done += wanted.size

			continue
		}

		err = e.fetchModel(ctx, wanted, counter)
		if err != nil {
			return err
		}
	}

	return nil
}

func (e *Engine) intact(wanted model) bool {
	file, err := os.Open(filepath.Join(e.folder, wanted.file))
	if err != nil {
		return false
	}

	defer func() { _ = file.Close() }()

	hash := sha256.New()

	_, err = io.Copy(hash, file)

	return err == nil && hex.EncodeToString(hash.Sum(nil)) == wanted.sum
}

func (e *Engine) fetchModel(ctx context.Context, wanted model, counter *byteCounter) error {
	part, err := os.CreateTemp(e.folder, wanted.file+partPattern)
	if err != nil {
		return fmt.Errorf("make a file for the model: %w", err)
	}

	defer func() {
		_ = part.Close()
		_ = os.Remove(part.Name())
	}()

	sum, err := receive(ctx, wanted, part, counter)
	if err != nil {
		return err
	}

	if sum != wanted.sum {
		return fmt.Errorf("%s: %w", wanted.file, errWrongModel)
	}

	err = part.Sync()
	if err != nil {
		return fmt.Errorf("write the model: %w", err)
	}

	err = os.Rename(part.Name(), filepath.Join(e.folder, wanted.file))
	if err != nil {
		return fmt.Errorf("keep the model: %w", err)
	}

	return nil
}

func receive(
	ctx context.Context, wanted model, destination, counter io.Writer,
) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, wanted.address, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("build the download of %s: %w", wanted.file, err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", wanted.file, err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %w with status %d", wanted.file, errRefused, response.StatusCode)
	}

	hash := sha256.New()

	_, err = io.Copy(
		io.MultiWriter(destination, hash, counter), io.LimitReader(response.Body, wanted.size+1),
	)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", wanted.file, err)
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}
