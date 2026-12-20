// Package browser provides the generic Liongo browser runtime and Workflow SPI.
//
// It intentionally contains no platform publishing workflows. The public API
// is frozen by ADR-0006 and design/browser-api.md; the T-004 implementation
// uses chromedp with Chrome/Chromium.
package browser

import (
	"context"
	"errors"
	"time"

	"github.com/chromedp/chromedp"
)

var (
	ErrClosed         = errors.New("browser: closed")
	ErrInvalidInput   = errors.New("browser: invalid input")
	ErrInvalidProfile = errors.New("browser: invalid profile")
	ErrProfileInUse   = errors.New("browser: profile in use")
)

const (
	defaultPageTimeout  = 30 * time.Second
	closeBrowserTimeout = 10 * time.Second
)

func noopAction() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(context.Context, *chromedp.Target) error { return nil })
}

// runStartup initializes a chromedp context. The caller's context governs
// whether startup may proceed, but startup itself is not interrupted midway;
// cancellation is checked before and after initialization. Using a derived
// context here would let its cancellation close the target/browser.
func runStartup(ctx, chromeCtx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := chromedp.Run(chromeCtx, noopAction()); err != nil {
		return err
	}
	return ctx.Err()
}

// closeChromeContext cancels a chromedp context with a bounded wait. It uses
// context.WithoutCancel so a previously cancelled parent does not prevent
// cleanup of the target/browser.
func closeChromeContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeBrowserTimeout)
	defer cancel()
	return chromedp.Cancel(closeCtx)
}

func validProfileName(name string) bool {
	if name == "" || name[0] == '.' || name[len(name)-1] == '.' {
		return false
	}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}
