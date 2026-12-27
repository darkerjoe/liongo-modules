// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/page
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// Page is a browser page/tab. It implements the Workflow SPI page port.
type Page struct {
	page    *rod.Page
	owner   *Context
	session *browserSession

	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error

	cleanupMu sync.Mutex
	cleanups  []func()
}

func (p *Page) addCleanup(fn func()) {
	if fn == nil {
		return
	}
	p.cleanupMu.Lock()
	p.cleanups = append(p.cleanups, fn)
	p.cleanupMu.Unlock()
}

func (p *Page) runCleanups() {
	p.cleanupMu.Lock()
	cleanups := p.cleanups
	p.cleanups = nil
	p.cleanupMu.Unlock()
	for _, fn := range cleanups {
		fn()
	}
}

func operationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultPageTimeout)
}

// Navigate navigates to url and waits for the page load event.
func (p *Page) Navigate(ctx context.Context, url string) error {
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("%w: url is required", ErrInvalidInput)
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	err := p.page.Context(pageCtx).Navigate(url)
	if err == nil {
		err = p.page.Context(pageCtx).WaitLoad()
	}
	return p.operationError(pageCtx, err)
}

// URL returns the current page URL.
func (p *Page) URL() string {
	if p.closed.Load() {
		return ""
	}
	info, err := p.page.Timeout(closeBrowserTimeout).Info()
	if err != nil {
		return ""
	}
	return info.URL
}

// Eval evaluates expression and returns a JSON-serializable result.
//
// When args are supplied, expression is evaluated inside a function invoked
// with the JSON-decoded arguments, so the script can read arguments[0],
// arguments[1], and so on.
func (p *Page) Eval(ctx context.Context, expression string, args ...any) (any, error) {
	expr := expression
	if len(args) > 0 {
		encoded := make([]string, len(args))
		for i, arg := range args {
			data, err := json.Marshal(arg)
			if err != nil {
				return nil, fmt.Errorf("browser: encode eval argument %d: %w", i, err)
			}
			encoded[i] = string(data)
		}
		expr = "(function(){return (" + expression + ");}).apply(null,[" + strings.Join(encoded, ",") + "])"
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	result, err := (&proto.RuntimeEvaluate{
		Expression:    expr,
		ReturnByValue: true,
		AwaitPromise:  true,
	}).Call(p.page.Context(pageCtx))
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	if result.ExceptionDetails != nil {
		message := result.ExceptionDetails.Text
		if ex := result.ExceptionDetails.Exception; ex != nil && ex.Description != "" {
			message = ex.Description
		}
		return nil, fmt.Errorf("browser: eval js error: %s", message)
	}
	if result.Result == nil {
		return nil, nil
	}
	return result.Result.Value.Val(), nil
}

// WaitVisible waits until selector matches a visible element. A non-positive
// timeout uses the implementation default (30 seconds).
func (p *Page) WaitVisible(ctx context.Context, selector string, timeout time.Duration) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	if timeout <= 0 {
		timeout = defaultPageTimeout
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pageCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err == nil {
		err = el.WaitVisible()
	}
	return p.operationError(pageCtx, err)
}

// Click clicks the element matched by selector.
func (p *Page) Click(ctx context.Context, selector string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err == nil {
		err = el.Click(proto.InputMouseButtonLeft, 1)
	}
	return p.operationError(pageCtx, err)
}

// Fill sets the value of the element matched by selector and dispatches
// input/change events so reactive form components observe the change.
func (p *Page) Fill(ctx context.Context, selector, value string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err == nil {
		_, err = el.Eval(`function(value) {
			this.focus();
			this.value = value;
			this.dispatchEvent(new Event('input', {bubbles: true}));
			this.dispatchEvent(new Event('change', {bubbles: true}));
		}`, value)
	}
	return p.operationError(pageCtx, err)
}

// Upload sets files on the file input matched by selector.
func (p *Page) Upload(ctx context.Context, selector string, files []string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("%w: upload files are required", ErrInvalidInput)
	}
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return fmt.Errorf("browser: upload file %q: %w", file, err)
		}
		if info.IsDir() {
			return fmt.Errorf("%w: upload path %q is a directory", ErrInvalidInput, file)
		}
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err == nil {
		err = el.SetFiles(files)
	}
	return p.operationError(pageCtx, err)
}

// Screenshot captures the current viewport as PNG.
func (p *Page) Screenshot(ctx context.Context) ([]byte, error) {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	result, err := p.page.Context(pageCtx).Screenshot(false, nil)
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	return result, nil
}

// HTML returns the page HTML.
func (p *Page) HTML(ctx context.Context) (string, error) {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	result, err := p.page.Context(pageCtx).HTML()
	if err != nil {
		return "", p.operationError(pageCtx, err)
	}
	return result, nil
}

// Close closes this page/tab. It is idempotent.
func (p *Page) Close() error {
	p.closeOnce.Do(func() {
		if p.closed.Swap(true) {
			return
		}
		p.runCleanups()
		if p.owner != nil {
			p.owner.removePage(p)
		}
		if p.session != nil {
			p.session.releasePage(p.page)
			return
		}
		p.closeErr = p.page.Timeout(closeBrowserTimeout).Close()
	})
	return p.closeErr
}

func (p *Page) markClosed() {
	p.closed.Store(true)
}

func (p *Page) operationError(ctx context.Context, err error) error {
	if p.closed.Load() {
		return ErrClosed
	}
	if err != nil && ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func requireSelector(selector string) error {
	if strings.TrimSpace(selector) == "" {
		return fmt.Errorf("%w: selector is required", ErrInvalidInput)
	}
	return nil
}
