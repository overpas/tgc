package main

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

const (
	quietZone = 3
	zones     = 2
)

func (t terminal) showQR(url string) error {
	code, err := qr.Encode(url, qr.L)
	if err != nil {
		return fmt.Errorf("draw the QR code: %w", err)
	}

	size := code.Size + zones*quietZone
	dark := func(column, row int) bool {
		column -= quietZone
		row -= quietZone

		return column >= 0 && row >= 0 && column < code.Size && row < code.Size &&
			code.Black(column, row)
	}

	var out strings.Builder

	if t.isTerminal() {
		out.WriteString("\x1b[2J\x1b[H")
	}

	out.WriteString("In Telegram on the phone open Settings, Devices, Link Desktop Device, " +
		"then scan this code:\n\n")

	for row := 0; row < size; row += 2 {
		for column := range size {
			foreground, background := "97", "107"
			if dark(column, row) {
				foreground = "30"
			}

			if dark(column, row+1) {
				background = "40"
			}

			out.WriteString("\x1b[" + foreground + ";" + background + "m▀")
		}

		out.WriteString("\x1b[0m\n")
	}

	out.WriteString("\nThe code changes about each 30 seconds. Ctrl+C stops setup.\n")

	_, err = fmt.Fprint(t.stdout, out.String())
	if err != nil {
		return fmt.Errorf("show the QR code: %w", err)
	}

	return nil
}
