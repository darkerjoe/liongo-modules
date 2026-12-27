// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/region
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"fmt"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// region is the concrete Region for a frame or a shadow root.
type region struct {
	page  *Page
	frame *rod.Page
	root  *rod.Element
}

var _ workflow.Region = (*region)(nil)

// Frame returns a scoped Region for the iframe matched by selector.
func (p *Page) Frame(ctx context.Context, selector string) (workflow.Region, error) {
	if err := requireSelector(selector); err != nil {
		return nil, err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	frame, err := el.Frame()
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	// The frame element was located with a short operation context; detach
	// the frame handle from that deadline so later Region calls can control
	// their own timeouts and the page pool can keep it long-lived.
	frame = frame.Context(context.Background())
	return &region{page: p, frame: frame}, nil
}

// Shadow returns a scoped Region for the shadow root of the element matched
// by selector.
func (p *Page) Shadow(ctx context.Context, selector string) (workflow.Region, error) {
	if err := requireSelector(selector); err != nil {
		return nil, err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	root, err := el.ShadowRoot()
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	root = root.Context(context.Background())
	return &region{page: p, root: root}, nil
}

func (r *region) rodPage() *rod.Page {
	if r.frame != nil {
		return r.frame
	}
	return r.page.page
}

func (r *region) element(ctx context.Context, selector string) (*rod.Element, error) {
	if r.root != nil {
		return r.root.Context(ctx).Element(selector)
	}
	return r.rodPage().Context(ctx).Element(selector)
}

func (r *region) Eval(ctx context.Context, expression string, args ...any) (any, error) {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	script := "function() { return (" + expression + "); }"
	var (
		res *proto.RuntimeRemoteObject
		err error
	)
	if r.root != nil {
		res, err = r.root.Context(pageCtx).Eval(script, args...)
	} else {
		res, err = r.rodPage().Context(pageCtx).Eval(script, args...)
	}
	if err != nil {
		return nil, r.page.operationError(pageCtx, err)
	}
	if res == nil {
		return nil, nil
	}
	return res.Value.Val(), nil
}

func (r *region) WaitVisible(ctx context.Context, selector string, timeout time.Duration) error {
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
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = el.WaitVisible()
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) Click(ctx context.Context, selector string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = el.Click(proto.InputMouseButtonLeft, 1)
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) Fill(ctx context.Context, selector, value string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = fillElement(el, value)
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) Type(ctx context.Context, selector, text string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = typeElement(el, text)
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) Press(ctx context.Context, selector, key string) error {
	if selector == "" {
		return fmt.Errorf("%w: selector is required in a Region", ErrInvalidInput)
	}
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = pressElement(el, key)
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) Upload(ctx context.Context, selector string, files []string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	abs, err := validateFiles(files)
	if err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = el.SetFiles(abs)
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) DropFiles(ctx context.Context, selector string, files []string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	abs, err := validateFiles(files)
	if err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := r.element(pageCtx, selector)
	if err == nil {
		err = dropFiles(r.rodPage().Context(pageCtx), el, abs)
	}
	return r.page.operationError(pageCtx, err)
}

func (r *region) HTML(ctx context.Context) (string, error) {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	var (
		html string
		err  error
	)
	if r.root != nil {
		html, err = r.root.Context(pageCtx).HTML()
	} else {
		html, err = r.rodPage().Context(pageCtx).HTML()
	}
	if err != nil {
		return "", r.page.operationError(pageCtx, err)
	}
	return html, nil
}

func (r *region) Screenshot(ctx context.Context) ([]byte, error) {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	var (
		data []byte
		err  error
	)
	if r.root != nil {
		data, err = r.root.Context(pageCtx).Screenshot(proto.PageCaptureScreenshotFormatPng, 0)
	} else {
		data, err = r.rodPage().Context(pageCtx).Screenshot(false, nil)
	}
	if err != nil {
		return nil, r.page.operationError(pageCtx, err)
	}
	return data, nil
}
