//go:build nogui

package main

import "errors"

func runGUI(string) error {
	return errors.New("built without the window (-tags nogui); use --dump")
}
