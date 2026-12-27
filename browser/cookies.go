// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/cookies
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"fmt"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
	"github.com/go-rod/rod/lib/proto"
)

// Cookies returns cookies applicable to urls (or the current page when urls is
// empty). Cookie values are sensitive and must not be logged.
func (p *Page) Cookies(ctx context.Context, urls []string) ([]workflow.Cookie, error) {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	cookies, err := p.page.Context(pageCtx).Cookies(urls)
	if err != nil {
		return nil, p.operationError(pageCtx, err)
	}
	out := make([]workflow.Cookie, 0, len(cookies))
	for _, c := range cookies {
		var expires time.Time
		if !c.Session && c.Expires > 0 {
			expires = time.Unix(int64(c.Expires), 0)
		}
		out = append(out, workflow.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Expires:  expires,
			HTTPOnly: c.HTTPOnly,
			Secure:   c.Secure,
			SameSite: string(c.SameSite),
		})
	}
	return out, nil
}

// SetCookies sets browser cookies. A cookie should carry a URL or a
// domain/path; invalid combinations are reported by the browser.
func (p *Page) SetCookies(ctx context.Context, cookies []workflow.Cookie) error {
	if len(cookies) == 0 {
		return nil
	}
	params := make([]*proto.NetworkCookieParam, 0, len(cookies))
	for _, c := range cookies {
		param := &proto.NetworkCookieParam{
			Name:     c.Name,
			Value:    c.Value,
			URL:      c.URL,
			Domain:   c.Domain,
			Path:     c.Path,
			HTTPOnly: c.HTTPOnly,
			Secure:   c.Secure,
			SameSite: proto.NetworkCookieSameSite(c.SameSite),
		}
		if !c.Expires.IsZero() {
			param.Expires = proto.TimeSinceEpoch(c.Expires.Unix())
		}
		params = append(params, param)
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	if err := p.page.Context(pageCtx).SetCookies(params); err != nil {
		return p.operationError(pageCtx, err)
	}
	return nil
}

// ClearCookies removes all cookies from the current browser session.
func (p *Page) ClearCookies(ctx context.Context) error {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	if err := p.page.Context(pageCtx).SetCookies(nil); err != nil {
		return p.operationError(pageCtx, err)
	}
	return nil
}

// LocalStorage returns a snapshot of the current origin's localStorage.
func (p *Page) LocalStorage(ctx context.Context) (map[string]string, error) {
	return p.readStorage(ctx, "localStorage")
}

// SetLocalStorage writes all provided entries to localStorage.
func (p *Page) SetLocalStorage(ctx context.Context, values map[string]string) error {
	return p.writeStorage(ctx, "localStorage", values)
}

// ClearLocalStorage clears localStorage for the current origin.
func (p *Page) ClearLocalStorage(ctx context.Context) error {
	_, err := p.Eval(ctx, "localStorage.clear(), true")
	return err
}

// SessionStorage returns a snapshot of the current origin's sessionStorage.
func (p *Page) SessionStorage(ctx context.Context) (map[string]string, error) {
	return p.readStorage(ctx, "sessionStorage")
}

// SetSessionStorage writes all provided entries to sessionStorage.
func (p *Page) SetSessionStorage(ctx context.Context, values map[string]string) error {
	return p.writeStorage(ctx, "sessionStorage", values)
}

// ClearSessionStorage clears sessionStorage for the current origin.
func (p *Page) ClearSessionStorage(ctx context.Context) error {
	_, err := p.Eval(ctx, "sessionStorage.clear(), true")
	return err
}

func (p *Page) readStorage(ctx context.Context, kind string) (map[string]string, error) {
	result, err := p.Eval(ctx, "Object.fromEntries(Object.entries("+kind+"))")
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	values, ok := result.(map[string]any)
	if !ok {
		if result == nil {
			return out, nil
		}
		return nil, fmt.Errorf("browser: %s returned unexpected type %T", kind, result)
	}
	for key, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("browser: %s value for %q is not a string", kind, key)
		}
		out[key] = text
	}
	return out, nil
}

func (p *Page) writeStorage(ctx context.Context, kind string, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	expression := "Object.entries(arguments[0]).forEach(([key, value]) => " +
		kind + ".setItem(key, value)), true"
	_, err := p.Eval(ctx, expression, values)
	return err
}
