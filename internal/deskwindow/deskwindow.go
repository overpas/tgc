package deskwindow

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

type Target int

const (
	Terminal Target = iota
	DesktopApp
)

const (
	scriptPattern = "tgc-desk-*.command"
	scriptMode    = 0o700
	secretPrefix  = "TGC_"
)

type openError string

func (e openError) Error() string {
	return string(e)
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func quoteAll(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, quote(value))
	}

	return strings.Join(quoted, " ")
}

func scriptText(folder string, command []string) string {
	return "#!/bin/sh\n" +
		`rm -f -- "$0"` + "\n" +
		"cd " + quote(folder) + " || exit 1\n" +
		"exec " + quoteAll(command) + "\n"
}

func writeScript(folder string, command []string) (string, error) {
	file, err := os.CreateTemp("", scriptPattern)
	if err != nil {
		return "", fmt.Errorf("make the script of the window: %w", err)
	}

	_, err = file.WriteString(scriptText(folder, command))
	if err == nil {
		err = file.Chmod(scriptMode)
	}

	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}

	if err != nil {
		_ = os.Remove(file.Name())

		return "", fmt.Errorf("write the script of the window: %w", err)
	}

	return file.Name(), nil
}

func openScript(folder string, command []string, open func(script string) error) error {
	script, err := writeScript(folder, command)
	if err != nil {
		return err
	}

	err = open(script)
	if err != nil {
		_ = os.Remove(script)
	}

	return err
}

func escapeSequences() *regexp.Regexp {
	return regexp.MustCompile(
		"\x1b\\[[0-?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b[ -/]*[0-~]",
	)
}

func failureOf(output []byte, cause error) error {
	text := escapeSequences().ReplaceAllString(string(output), "")
	text = strings.NewReplacer("\r", "\n", "^D", "", "\b", "").Replace(text)

	for _, line := range slices.Backward(strings.Split(text, "\n")) {
		reason := strings.TrimRight(strings.TrimSpace(line), ".")
		if reason != "" {
			return openError(reason)
		}
	}

	return openError(cause.Error())
}

func childEnvironment(environment []string) []string {
	return slices.DeleteFunc(slices.Clone(environment), func(entry string) bool {
		return strings.HasPrefix(entry, secretPrefix)
	})
}
