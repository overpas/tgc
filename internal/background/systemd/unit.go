package systemd

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	execKey        = "ExecStart="
	environmentKey = "Environment="
	appendPrefix   = "append:"
	userFolder     = "systemd/user"
	configFolder   = ".config"
	stateFolder    = ".local/state"
	logFolder      = "tgc"
	logName        = "tgc.log"
)

var errUnit = errors.New("the unit file is not a unit file that tgc wrote")

type Service struct {
	Program     string
	Environment map[string]string
	LogPath     string
	RestartWait int
	StopWait    int
}

type Status struct {
	Loaded  bool
	Running bool
}

func UnitPath(home, configHome, name string) string {
	if !filepath.IsAbs(configHome) {
		configHome = filepath.Join(home, configFolder)
	}

	return filepath.Join(configHome, userFolder, name)
}

func LogPath(home, stateHome string) string {
	if !filepath.IsAbs(stateHome) {
		stateHome = filepath.Join(home, stateFolder)
	}

	return filepath.Join(stateHome, logFolder, logName)
}

func escape(value string, dollar bool) string {
	var out strings.Builder

	out.WriteByte('"')

	for _, char := range value {
		switch char {
		case '\\':
			out.WriteString(`\\`)
		case '"':
			out.WriteString(`\"`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		case '%':
			out.WriteString("%%")
		case '$':
			if dollar {
				out.WriteString("$$")
			} else {
				out.WriteRune(char)
			}
		default:
			out.WriteRune(char)
		}
	}

	out.WriteByte('"')

	return out.String()
}

func Render(service Service) []byte {
	var out strings.Builder

	out.WriteString("[Unit]\nDescription=tgc\nStartLimitIntervalSec=0\n\n[Service]\nType=simple\n")
	out.WriteString(execKey + escape(service.Program, true) + "\n")

	for _, name := range slices.Sorted(maps.Keys(service.Environment)) {
		out.WriteString(
			environmentKey + escape(name+"="+service.Environment[name], false) + "\n",
		)
	}

	out.WriteString("Restart=on-failure\n")
	out.WriteString("RestartSec=" + strconv.Itoa(service.RestartWait) + "\n")
	out.WriteString("TimeoutStopSec=" + strconv.Itoa(service.StopWait) + "\n")
	out.WriteString("KillMode=mixed\n")
	out.WriteString("StandardOutput=" + appendPrefix + percent(service.LogPath) + "\n")
	out.WriteString("StandardError=" + appendPrefix + percent(service.LogPath) + "\n")
	out.WriteString("\n[Install]\nWantedBy=default.target\n")

	return []byte(out.String())
}

func percent(value string) string {
	return strings.ReplaceAll(value, "%", "%%")
}

func unquote(text string, dollar bool) (string, error) {
	if len(text) < 2 || text[0] != '"' || text[len(text)-1] != '"' {
		return "", fmt.Errorf("%w: %s is not quoted", errUnit, text)
	}

	inner := text[1 : len(text)-1]

	var out strings.Builder

	for index := 0; index < len(inner); index++ {
		char := inner[index]
		next := byte(0)

		if index+1 < len(inner) {
			next = inner[index+1]
		}

		switch {
		case char == '\\' && next != 0:
			out.WriteByte(unescaped(next))

			index++
		case char == '%' && next == '%', char == '$' && next == '$' && dollar:
			out.WriteByte(char)

			index++
		default:
			out.WriteByte(char)
		}
	}

	return out.String(), nil
}

func unescaped(char byte) byte {
	switch char {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	}

	return char
}

func Parse(data []byte) (Service, error) {
	service := Service{
		Program: "", Environment: map[string]string{}, LogPath: "", RestartWait: 0, StopWait: 0,
	}
	found := false

	for line := range strings.SplitSeq(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, execKey):
			program, err := unquote(strings.TrimPrefix(line, execKey), true)
			if err != nil {
				return Service{}, err
			}

			service.Program = program
			found = true
		case strings.HasPrefix(line, environmentKey):
			assignment, err := unquote(strings.TrimPrefix(line, environmentKey), false)
			if err != nil {
				return Service{}, err
			}

			name, value, _ := strings.Cut(assignment, "=")
			service.Environment[name] = value
		}
	}

	if !found || service.Program == "" {
		return Service{}, fmt.Errorf("%w: no program", errUnit)
	}

	return service, nil
}

func ParseShow(output string) Status {
	values := map[string]string{}

	for line := range strings.SplitSeq(output, "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if found {
			values[name] = value
		}
	}

	pid, _ := strconv.Atoi(values["MainPID"])

	loaded := values["LoadState"] == "loaded" && values["ActiveState"] != "inactive" &&
		values["ActiveState"] != ""
	running := loaded && (values["SubState"] == "running" || pid > 0)

	return Status{Loaded: loaded, Running: running}
}
