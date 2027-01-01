package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/stanlyzoolo/keepkit/internal/loader"
)

func openTrackerForTUI() ([]loader.ToolMeta, loader.Tracker, error) {
	// Never take a recovery decision from redirected input.
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return loader.OpenTracker()
	}
	return promptTrackerRecovery(os.Stdin, os.Stderr)
}

func promptTrackerRecovery(in io.Reader, out io.Writer) ([]loader.ToolMeta, loader.Tracker, error) {
	meta, tracker, loadErr := loader.OpenTracker()
	if !errors.Is(loadErr, loader.ErrTrackerInvalid) {
		return meta, tracker, loadErr
	}
	damaged, err := tracker.RestorePrevious(func(count int) bool {
		_, _ = fmt.Fprintf(out, "KeepKit cannot read meta.yaml. Restore meta.yaml.previous (tool count %d)?\nThe damaged file will be kept separately. [y/N] ", count)
		answer, err := bufio.NewReader(in).ReadString('\n')
		return err == nil && strings.EqualFold(strings.TrimSpace(answer), "y")
	})
	if err != nil {
		return nil, tracker, fmt.Errorf("%w (recovery unavailable: %v)", loadErr, err)
	}
	if damaged == "" {
		return nil, tracker, loadErr
	}
	_, _ = fmt.Fprintf(out, "Restored meta.yaml. Damaged file saved to %q.\n", damaged)
	return loader.OpenTracker()
}
