// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/download
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
	"github.com/go-rod/rod/lib/proto"
)

// Download clicks selector and waits for the resulting browser download to
// complete. dir is created if needed; the returned Path is the downloaded file
// under dir.
func (p *Page) Download(ctx context.Context, selector, dir string) (workflow.Download, error) {
	if err := requireSelector(selector); err != nil {
		return workflow.Download{}, err
	}
	if strings.TrimSpace(dir) == "" {
		return workflow.Download{}, fmt.Errorf("%w: download directory is required", ErrInvalidInput)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return workflow.Download{}, fmt.Errorf("browser: resolve download directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return workflow.Download{}, fmt.Errorf("browser: create download directory: %w", err)
	}
	if p.session == nil {
		return workflow.Download{}, ErrClosed
	}

	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err != nil {
		return workflow.Download{}, p.operationError(pageCtx, err)
	}

	p.session.downloadMu.Lock()
	defer p.session.downloadMu.Unlock()
	wait := p.session.browser.Context(pageCtx).WaitDownload(absDir)
	if err := el.Click(proto.InputMouseButtonLeft, 1); err != nil {
		cancel()
		_ = wait()
		return workflow.Download{}, p.operationError(pageCtx, err)
	}
	start := wait()
	if start == nil {
		if pageCtx.Err() != nil {
			return workflow.Download{}, pageCtx.Err()
		}
		return workflow.Download{}, fmt.Errorf("browser: download did not start")
	}
	return workflow.Download{
		Path:              filepath.Join(absDir, start.GUID),
		SuggestedFilename: start.SuggestedFilename,
		GUID:              start.GUID,
	}, nil
}
