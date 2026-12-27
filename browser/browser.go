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
// is frozen by ADR-0006 and design/browser-api.md; the T-004 implementation
// used chromedp, and the Rod runtime replaces it as the internal driver.
package browser

import (
	"errors"
	"time"
)

var (
	ErrClosed         = errors.New("browser: closed")
	ErrInvalidInput   = errors.New("browser: invalid input")
	ErrInvalidProfile = errors.New("browser: invalid profile")
	// ErrProfileInUse is retained for compatibility. Persistent Profile
	// sessions are shared by the Manager; new code should not depend on it.
	ErrProfileInUse    = errors.New("browser: profile in use")
	ErrAccountNotFound = errors.New("browser: account not found")
	ErrAccountExists   = errors.New("browser: account already exists")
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
