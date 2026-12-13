package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBase     = "https://github.com/overpas/tgc"
	lookupTimeout   = 30 * time.Second
	downloadTimeout = 5 * time.Minute
	maxDownloadMiB  = 100
	bytesInMiB      = 1 << 20
	maxDownload     = maxDownloadMiB * bytesInMiB
	maxChecksums    = 1 << 20
	binaryName      = "tgc"
	binaryMode      = 0o755
	tagPrefix       = "v"
	tagFolder       = "tag"
	versionParts    = 3
)

var (
	errNoRelease  = errors.New("the release page names no version")
	errBadVersion = errors.New("not a version")
	errStatus     = errors.New("unexpected answer from the release server")
	errTooLarge   = errors.New("the download is too large")
	errNoChecksum = errors.New("checksums.txt has no line for the archive")
	errMismatch   = errors.New("the checksum of the archive does not match")
	errNoBinary   = errors.New("the archive holds no tgc file")
)

type semver struct {
	numbers [versionParts]int
	pre     []string
}

func parse(text string) (semver, error) {
	text = strings.TrimPrefix(text, tagPrefix)

	core, pre, hasPre := strings.Cut(text, "-")
	fields := strings.Split(core, ".")

	if len(fields) != versionParts {
		return semver{}, fmt.Errorf("%w: %q", errBadVersion, text)
	}

	var parsed semver

	for index, field := range fields {
		number, err := strconv.Atoi(field)
		if err != nil || number < 0 {
			return semver{}, fmt.Errorf("%w: %q", errBadVersion, text)
		}

		parsed.numbers[index] = number
	}

	if hasPre {
		parsed.pre = strings.Split(pre, ".")
	}

	return parsed, nil
}

func comparePre(left, right []string) int {
	switch {
	case len(left) == 0 && len(right) == 0:
		return 0
	case len(left) == 0:
		return 1
	case len(right) == 0:
		return -1
	}

	for index := range min(len(left), len(right)) {
		if order := compareIdentifier(left[index], right[index]); order != 0 {
			return order
		}
	}

	return compareInts(len(left), len(right))
}

func compareIdentifier(left, right string) int {
	leftNumber, leftErr := strconv.Atoi(left)
	rightNumber, rightErr := strconv.Atoi(right)

	switch {
	case leftErr == nil && rightErr == nil:
		return compareInts(leftNumber, rightNumber)
	case leftErr == nil:
		return -1
	case rightErr == nil:
		return 1
	}

	return strings.Compare(left, right)
}

func compareInts(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}

	return 0
}

func Newer(candidate, current string) (bool, error) {
	left, err := parse(candidate)
	if err != nil {
		return false, err
	}

	right, err := parse(current)
	if err != nil {
		return false, err
	}

	for index := range versionParts {
		if order := compareInts(left.numbers[index], right.numbers[index]); order != 0 {
			return order > 0, nil
		}
	}

	return comparePre(left.pre, right.pre) > 0, nil
}

type Source struct {
	base string
	arch string
}

func Default(ctx context.Context) Source {
	return Source{base: base(), arch: Arch(ctx)}
}

func (s Source) Latest(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/releases/latest", nil)
	if err != nil {
		return "", fmt.Errorf("ask for the latest release: %w", err)
	}

	client := &http.Client{
		Transport: nil, Jar: nil, Timeout: 0,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("ask for the latest release: %w", err)
	}

	_ = response.Body.Close()

	location, err := response.Location()
	if err != nil {
		return "", fmt.Errorf("%w: status %d", errNoRelease, response.StatusCode)
	}

	return versionOfTag(location)
}

func versionOfTag(location *url.URL) (string, error) {
	folder, tag := path.Split(location.Path)
	if path.Base(path.Clean(folder)) != tagFolder || !strings.HasPrefix(tag, tagPrefix) {
		return "", fmt.Errorf("%w: %s", errNoRelease, location.Path)
	}

	version := strings.TrimPrefix(tag, tagPrefix)

	_, err := parse(version)
	if err != nil {
		return "", err
	}

	return version, nil
}

func get(ctx context.Context, address string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", address, err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", address, err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %w: status %d", address, errStatus, response.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", address, err)
	}

	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download %s: %w", address, errTooLarge)
	}

	return data, nil
}

func checksumOf(sums []byte, name string) (string, error) {
	for line := range strings.SplitSeq(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}

	return "", fmt.Errorf("%w: %s", errNoChecksum, name)
}

func extract(archive []byte, destination string) error {
	zipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("open the archive: %w", err)
	}

	defer func() { _ = zipped.Close() }()

	reader := tar.NewReader(zipped)

	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return errNoBinary
		}

		if err != nil {
			return fmt.Errorf("read the archive: %w", err)
		}

		if header.Typeflag != tar.TypeReg || path.Clean(header.Name) != binaryName {
			continue
		}

		return writeBinary(destination, io.LimitReader(reader, maxDownload+1))
	}
}

func writeBinary(destination string, source io.Reader) error {
	root, err := os.OpenRoot(filepath.Dir(destination))
	if err != nil {
		return fmt.Errorf("open the folder of %s: %w", destination, err)
	}

	defer func() { _ = root.Close() }()

	file, err := root.OpenFile(
		filepath.Base(destination), os.O_CREATE|os.O_EXCL|os.O_WRONLY, binaryMode,
	)
	if err != nil {
		return fmt.Errorf("make %s: %w", destination, err)
	}

	written, err := io.Copy(file, source)
	if err == nil && written > maxDownload {
		err = errTooLarge
	}

	if err == nil {
		err = file.Chmod(binaryMode)
	}

	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}

	if err != nil {
		_ = root.Remove(filepath.Base(destination))

		return fmt.Errorf("write %s: %w", destination, err)
	}

	return nil
}

func (s Source) Fetch(ctx context.Context, version, destination string) error {
	name := "tgc-darwin-" + s.arch + ".tar.gz"
	folder := s.base + "/releases/download/" + tagPrefix + version + "/"

	sums, err := get(ctx, folder+"checksums.txt", maxChecksums)
	if err != nil {
		return err
	}

	want, err := checksumOf(sums, name)
	if err != nil {
		return err
	}

	archive, err := get(ctx, folder+name, maxDownload)
	if err != nil {
		return err
	}

	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != want {
		return fmt.Errorf("%w: %s", errMismatch, name)
	}

	return extract(archive, destination)
}
