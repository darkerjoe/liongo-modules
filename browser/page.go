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

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

// Page is a browser page/tab. It implements the Workflow SPI page port.
type Page struct {
	ctx      context.Context
	targetID target.ID
	owner    *Context
	first    bool

	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// Navigate navigates to url and waits for completion.
func (p *Page) Navigate(ctx context.Context, url string) error {
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("%w: url is required", ErrInvalidInput)
	}
	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	err = chromedp.Do(pageCtx, chromedp.Navigate(url))
	return p.operationError(ctx, err)
}

// URL returns the current page URL.
func (p *Page) URL() string {
	if p.closed.Load() {
		return ""
	}
	ctx, cancel := context.WithTimeout(p.ctx, closeBrowserTimeout)
	defer cancel()
	url, err := chromedp.Run(ctx, chromedp.Location())
	if err != nil {
		return ""
	}
	return url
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

	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	result, err := chromedp.Run(pageCtx, chromedp.Evaluate[any](expr))
	if err != nil {
		return nil, p.operationError(ctx, err)
	}
	return result, nil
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
	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	waitCtx, cancel := context.WithTimeout(pageCtx, timeout)
	defer cancel()
	err = chromedp.Do(waitCtx, chromedp.WaitVisible(chromedp.CSS(selector)))
	return p.operationError(ctx, err)
}

// Click clicks the element matched by selector.
func (p *Page) Click(ctx context.Context, selector string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	err = chromedp.Do(pageCtx, chromedp.Click(chromedp.CSS(selector)))
	return p.operationError(ctx, err)
}

// Fill sets the value of the element matched by selector and dispatches
// input/change events so reactive form components observe the change.
func (p *Page) Fill(ctx context.Context, selector, value string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	selectorJSON, err := json.Marshal(selector)
	if err != nil {
		return fmt.Errorf("browser: encode selector: %w", err)
	}
	valueJSON, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("browser: encode fill value: %w", err)
	}
	expression := `(function(){` +
		`const el=document.querySelector(` + string(selectorJSON) + `);` +
		`if(!el){throw new Error("element not found");}` +
		`el.focus();` +
		`el.value=` + string(valueJSON) + `;` +
		`el.dispatchEvent(new Event("input",{bubbles:true}));` +
		`el.dispatchEvent(new Event("change",{bubbles:true}));` +
		`return true;})()`

	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	_, err = chromedp.Run(pageCtx, chromedp.Evaluate[bool](expression))
	return p.operationError(ctx, err)
}

// Upload attaches files to the file input matched by selector.
func (p *Page) Upload(ctx context.Context, selector string, files []string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("%w: at least one upload file is required", ErrInvalidInput)
	}
	for _, file := range files {
		if strings.TrimSpace(file) == "" {
			return fmt.Errorf("%w: upload file path is empty", ErrInvalidInput)
		}
		info, err := os.Stat(file)
		if err != nil {
			return fmt.Errorf("browser: upload file %q: %w", file, err)
		}
		if info.IsDir() {
			return fmt.Errorf("%w: upload path %q is a directory", ErrInvalidInput, file)
		}
	}
	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	err = chromedp.Do(pageCtx, chromedp.SetUploadFiles(chromedp.CSS(selector), files))
	return p.operationError(ctx, err)
}

// Screenshot captures the page as PNG bytes.
func (p *Page) Screenshot(ctx context.Context) ([]byte, error) {
	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	data, err := chromedp.Run(pageCtx, chromedp.CaptureScreenshot())
	if err != nil {
		return nil, p.operationError(ctx, err)
	}
	return data, nil
}

// HTML returns the current page HTML.
func (p *Page) HTML(ctx context.Context) (string, error) {
	pageCtx, done, err := p.begin(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	html, err := chromedp.Run(pageCtx, chromedp.Evaluate[string]("document.documentElement.outerHTML"))
	if err != nil {
		return "", p.operationError(ctx, err)
	}
	return html, nil
}

// markClosed marks the page closed without sending target commands. It is used
// when the owning browser process is being closed as a whole.
func (p *Page) markClosed() {
	p.closeOnce.Do(func() {
		p.closed.Store(true)
		if p.owner != nil {
			p.owner.removePage(p)
		}
	})
}

// Close closes the page. It is idempotent.
func (p *Page) Close() error {
	p.closeOnce.Do(func() {
		p.closed.Store(true)
		if p.owner != nil {
			p.owner.removePage(p)
		}
		if p.first {
			if p.ctx == nil || p.targetID == "" {
				return
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), closeBrowserTimeout)
			defer cancel()
			_, p.closeErr = chromedp.CallBrowser(ctx, target.CloseTarget, target.CloseTargetParams{TargetID: p.targetID})
			return
		}
		p.closeErr = closeChromeContext(p.ctx)
	})
	return p.closeErr
}

func (p *Page) begin(ctx context.Context) (context.Context, context.CancelFunc, error) {
	if p.closed.Load() {
		return nil, nil, ErrClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	pageCtx, cancel := context.WithCancel(p.ctx)
	stop := context.AfterFunc(ctx, cancel)
	return pageCtx, func() {
		stop()
		cancel()
	}, nil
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
