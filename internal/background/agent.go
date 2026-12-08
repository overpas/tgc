package background

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const exitWait = 30 * time.Second

const (
	label          = "com.github.overpas.tgc"
	markerName     = "TGC_BACKGROUND"
	launchAgents   = "Library/LaunchAgents"
	agentDirMode   = 0o755
	privateDirMode = 0o700
	privateMode    = 0o600
	throttleWait   = 5
	plistHead      = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" ` +
		`"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`
)

type Agent struct {
	Program     string
	Environment map[string]string
}

func plistPath(home string) string {
	return filepath.Join(home, launchAgents, label+".plist")
}

func escape(value string) string {
	var out bytes.Buffer

	_ = xml.EscapeText(&out, []byte(value))

	return out.String()
}

func render(agent Agent, logPath string) []byte {
	var out strings.Builder

	out.WriteString(plistHead)
	fmt.Fprintf(&out, "<key>Label</key>\n<string>%s</string>\n", escape(label))
	fmt.Fprintf(
		&out, "<key>ProgramArguments</key>\n<array>\n<string>%s</string>\n</array>\n",
		escape(agent.Program),
	)
	out.WriteString("<key>RunAtLoad</key>\n<true/>\n")
	out.WriteString("<key>KeepAlive</key>\n<dict>\n<key>SuccessfulExit</key>\n<false/>\n</dict>\n")
	fmt.Fprintf(&out, "<key>ThrottleInterval</key>\n<integer>%d</integer>\n", throttleWait)
	fmt.Fprintf(&out, "<key>ExitTimeOut</key>\n<integer>%d</integer>\n", int(exitWait/time.Second))
	fmt.Fprintf(&out, "<key>StandardOutPath</key>\n<string>%s</string>\n", escape(logPath))
	fmt.Fprintf(&out, "<key>StandardErrorPath</key>\n<string>%s</string>\n", escape(logPath))
	out.WriteString("<key>EnvironmentVariables</key>\n<dict>\n")

	environment := maps.Clone(agent.Environment)
	if environment == nil {
		environment = map[string]string{}
	}

	environment[markerName] = "1"

	names := slices.Sorted(maps.Keys(environment))

	for _, name := range names {
		fmt.Fprintf(
			&out, "<key>%s</key>\n<string>%s</string>\n", escape(name), escape(environment[name]),
		)
	}

	out.WriteString("</dict>\n</dict>\n</plist>\n")

	return []byte(out.String())
}

func Install(home string, agent Agent) error {
	err := os.MkdirAll(filepath.Dir(plistPath(home)), agentDirMode)
	if err != nil {
		return fmt.Errorf("make the folder of the agent file: %w", err)
	}

	logPath := LogPath(home)

	err = os.MkdirAll(filepath.Dir(logPath), privateDirMode)
	if err != nil {
		return fmt.Errorf("make the folder of the log: %w", err)
	}

	log, err := openIn(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY)
	if err != nil {
		return fmt.Errorf("make the log: %w", err)
	}

	err = log.Close()
	if err != nil {
		return fmt.Errorf("make the log: %w", err)
	}

	err = os.WriteFile(plistPath(home), render(agent, logPath), privateMode)
	if err != nil {
		return fmt.Errorf("write the agent file: %w", err)
	}

	err = os.Chmod(plistPath(home), privateMode)
	if err != nil {
		return fmt.Errorf("protect the agent file: %w", err)
	}

	return nil
}

func Read(home string) (Agent, bool, error) {
	file, err := openIn(plistPath(home), os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return emptyAgent(), false, nil
	}

	if err != nil {
		return Agent{}, false, fmt.Errorf("read the agent file: %w", err)
	}

	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(file)
	if err != nil {
		return Agent{}, false, fmt.Errorf("read the agent file: %w", err)
	}

	agent, err := parse(data)
	if err != nil {
		return Agent{}, false, err
	}

	return agent, true, nil
}

func Remove(home string) error {
	err := os.Remove(plistPath(home))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete the agent file: %w", err)
	}

	return nil
}

func emptyAgent() Agent {
	return Agent{Program: "", Environment: nil}
}

func openIn(path string, flag int) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("open the folder of %s: %w", filepath.Base(path), err)
	}

	defer func() { _ = root.Close() }()

	file, err := root.OpenFile(filepath.Base(path), flag, privateMode)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}

	return file, nil
}

func TakeLaunchdMarker() bool {
	marked := os.Getenv(markerName) != ""

	_ = os.Unsetenv(markerName)

	return marked
}
