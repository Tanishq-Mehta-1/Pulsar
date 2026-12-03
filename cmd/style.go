package main

import (
	"fmt"
	"os"
)

func isTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func useColor(f *os.File) bool {
	if !isTTY(f) {
		return false
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return true
}

func colorize(f *os.File, code, text string) string {
	if !useColor(f) {
		return text
	}
	return "\033[" + code + "m" + text + "\033[0m"
}

func styleBold(f *os.File, text string) string  { return colorize(f, "1", text) }
func styleDim(f *os.File, text string) string   { return colorize(f, "2", text) }
func styleRed(f *os.File, text string) string   { return colorize(f, "31", text) }
func styleGreen(f *os.File, text string) string { return colorize(f, "32", text) }
func styleBlue(f *os.File, text string) string  { return colorize(f, "1;34", text) }
func styleCyan(f *os.File, text string) string  { return colorize(f, "1;36", text) }

func printError(err error) {
	prefix := styleRed(os.Stderr, "error:")
	fmt.Fprintf(os.Stderr, "%s %v\n", prefix, err)
}
