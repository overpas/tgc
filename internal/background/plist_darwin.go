//go:build darwin

package background

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
)

var errPlist = errors.New("the agent file is not a plist that tgc wrote")

func parse(data []byte) (Agent, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))

	for {
		token, err := decoder.Token()
		if err != nil {
			return Agent{}, fmt.Errorf("%w: %w", errPlist, err)
		}

		start, isStart := token.(xml.StartElement)
		if !isStart || start.Name.Local != "dict" {
			continue
		}

		value, err := readValue(decoder, start)
		if err != nil {
			return Agent{}, err
		}

		return agentOf(value)
	}
}

func readValue(decoder *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict":
		return readDict(decoder)
	case "array":
		return readArray(decoder)
	case "true", "false":
		return "", skip(decoder)
	}

	var text string

	err := decoder.DecodeElement(&text, &start)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errPlist, err)
	}

	return text, nil
}

func skip(decoder *xml.Decoder) error {
	err := decoder.Skip()
	if err != nil {
		return fmt.Errorf("%w: %w", errPlist, err)
	}

	return nil
}

func readDict(decoder *xml.Decoder) (map[string]any, error) {
	values := map[string]any{}
	key := ""

	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errPlist, err)
		}

		switch element := token.(type) {
		case xml.EndElement:
			return values, nil
		case xml.StartElement:
			if element.Name.Local == "key" {
				err = decoder.DecodeElement(&key, &element)
				if err != nil {
					return nil, fmt.Errorf("%w: %w", errPlist, err)
				}

				continue
			}

			values[key], err = readValue(decoder, element)
			if err != nil {
				return nil, err
			}
		}
	}
}

func readArray(decoder *xml.Decoder) ([]any, error) {
	values := []any{}

	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errPlist, err)
		}

		switch element := token.(type) {
		case xml.EndElement:
			return values, nil
		case xml.StartElement:
			value, readErr := readValue(decoder, element)
			if readErr != nil {
				return nil, readErr
			}

			values = append(values, value)
		}
	}
}

func agentOf(value any) (Agent, error) {
	values, isDict := value.(map[string]any)
	if !isDict {
		return Agent{}, errPlist
	}

	arguments, _ := values["ProgramArguments"].([]any)
	raw, _ := values["EnvironmentVariables"].(map[string]any)

	if len(arguments) == 0 {
		return Agent{}, fmt.Errorf("%w: no program", errPlist)
	}

	program, _ := arguments[0].(string)
	environment := make(map[string]string, len(raw))

	for name, item := range raw {
		if name == markerName {
			continue
		}

		text, _ := item.(string)
		environment[name] = text
	}

	return Agent{Program: program, Environment: environment}, nil
}
