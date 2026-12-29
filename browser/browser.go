// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/browser
// +----------------------------------------------------------------------
// Package browser provides the generic Liongo browser runtime and Workflow SPI.
//
// It intentionally contains no platform publishing workflows. The public API
// is documented by the browser project documentation (api/browser.md and
// api/workflow-spi.md); ADR-0006 and ADR-0007 record the module boundary.
package browser

import (
	"errors"
	"time"
)

var (
	// ErrClosed reports that a Manager, Worker, Context, Page, or AccountManager is closed.
	ErrClosed = errors.New("browser: closed")
	// ErrInvalidInput reports invalid caller input such as an empty URL or selector.
	ErrInvalidInput = errors.New("browser: invalid input")
	// ErrInvalidProfile reports a Profile name that is not a single safe path segment.
	ErrInvalidProfile = errors.New("browser: invalid profile")
	// ErrProfileInUse is retained for compatibility. Persistent Profile
	// sessions are shared by the Manager; new code should not depend on it.
	ErrProfileInUse = errors.New("browser: profile in use")
	// ErrAccountNotFound reports that an account ID is not registered.
	ErrAccountNotFound = errors.New("browser: account not found")
	// ErrAccountExists reports a duplicate account ID or Profile assignment.
	ErrAccountExists = errors.New("browser: account already exists")
)

const (
	defaultPageTimeout  = 30 * time.Second
	closeBrowserTimeout = 10 * time.Second
)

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
