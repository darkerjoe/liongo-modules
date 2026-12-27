// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/input
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
)

// Type inserts text into the matched element using trusted browser input
// events. It is intended for contenteditable editors and custom inputs that do
// not accept a direct value assignment.
func (p *Page) Type(ctx context.Context, selector, text string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err == nil {
		err = el.Input(text)
	}
	return p.operationError(pageCtx, err)
}

// Press focuses the matched element and presses a key combination such as
// "Enter", "Backspace", "Tab", or "Control+A". An empty selector uses the
// current focus.
func (p *Page) Press(ctx context.Context, selector, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: key is required", ErrInvalidInput)
	}
	mods, main, err := parseKeyCombo(key)
	if err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()

	var actions *rod.KeyActions
	if selector == "" {
		actions = p.page.Context(pageCtx).KeyActions()
	} else {
		el, err := p.page.Context(pageCtx).Element(selector)
		if err != nil {
			return p.operationError(pageCtx, err)
		}
		actions, err = el.KeyActions()
		if err != nil {
			return p.operationError(pageCtx, err)
		}
	}
	err = actions.Press(mods...).Type(main).Do()
	return p.operationError(pageCtx, err)
}

// DropFiles drops local files onto the element matched by selector via CDP
// drag events.
func (p *Page) DropFiles(ctx context.Context, selector string, files []string) error {
	if err := requireSelector(selector); err != nil {
		return err
	}
	absFiles, err := validateFiles(files)
	if err != nil {
		return err
	}
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	el, err := p.page.Context(pageCtx).Element(selector)
	if err != nil {
		return p.operationError(pageCtx, err)
	}
	err = dropFiles(p.page.Context(pageCtx), el, absFiles)
	return p.operationError(pageCtx, err)
}

func validateFiles(files []string) ([]string, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: upload files are required", ErrInvalidInput)
	}
	abs := make([]string, 0, len(files))
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return nil, fmt.Errorf("browser: file %q: %w", file, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%w: path %q is a directory", ErrInvalidInput, file)
		}
		path, err := filepath.Abs(file)
		if err != nil {
			return nil, fmt.Errorf("browser: resolve file %q: %w", file, err)
		}
		abs = append(abs, path)
	}
	return abs, nil
}

func dropFiles(page *rod.Page, el *rod.Element, files []string) error {
	if err := el.ScrollIntoView(); err != nil {
		return err
	}
	shape, err := el.Shape()
	if err != nil {
		return err
	}
	if len(shape.Quads) == 0 || len(shape.Quads[0]) < 8 {
		return fmt.Errorf("browser: drop target has no visible shape")
	}
	quad := shape.Quads[0]
	x := (quad[0] + quad[2] + quad[4] + quad[6]) / 4
	y := (quad[1] + quad[3] + quad[5] + quad[7]) / 4
	data := &proto.InputDragData{
		Items:              []*proto.InputDragDataItem{{MIMEType: "application/octet-stream"}},
		Files:              files,
		DragOperationsMask: 1,
	}
	for _, eventType := range []proto.InputDispatchDragEventType{
		proto.InputDispatchDragEventTypeDragEnter,
		proto.InputDispatchDragEventTypeDragOver,
		proto.InputDispatchDragEventTypeDrop,
	} {
		if err := (proto.InputDispatchDragEvent{Type: eventType, X: x, Y: y, Data: data}).Call(page); err != nil {
			return err
		}
	}
	return nil
}

func parseKeyCombo(spec string) ([]input.Key, input.Key, error) {
	parts := strings.Split(spec, "+")
	if len(parts) == 0 {
		return nil, 0, fmt.Errorf("%w: empty key combination", ErrInvalidInput)
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, 0, fmt.Errorf("%w: invalid key combination %q", ErrInvalidInput, spec)
		}
	}

	var mods []input.Key
	for _, part := range parts[:len(parts)-1] {
		switch strings.ToLower(part) {
		case "ctrl", "control":
			mods = append(mods, input.ControlLeft)
		case "shift":
			mods = append(mods, input.ShiftLeft)
		case "alt", "option":
			mods = append(mods, input.AltLeft)
		case "meta", "cmd", "command", "win", "windows":
			mods = append(mods, input.MetaLeft)
		default:
			return nil, 0, fmt.Errorf("%w: unsupported modifier %q", ErrInvalidInput, part)
		}
	}

	mainText := parts[len(parts)-1]
	if key, ok := namedKey(mainText); ok {
		return mods, key, nil
	}
	if utf8.RuneCountInString(mainText) != 1 {
		return nil, 0, fmt.Errorf("%w: unsupported key %q", ErrInvalidInput, mainText)
	}
	r, _ := utf8.DecodeRuneInString(mainText)
	if r >= 'A' && r <= 'Z' {
		r += 'a' - 'A'
		if len(mods) == 0 {
			mods = append(mods, input.ShiftLeft)
		}
	}
	if r > 127 {
		return nil, 0, fmt.Errorf("%w: use Type for non-ASCII text", ErrInvalidInput)
	}
	return mods, input.Key(r), nil
}

func namedKey(name string) (input.Key, bool) {
	key, ok := map[string]input.Key{
		"enter":      input.Enter,
		"return":     input.Enter,
		"tab":        input.Tab,
		"escape":     input.Escape,
		"esc":        input.Escape,
		"backspace":  input.Backspace,
		"delete":     input.Delete,
		"space":      input.Space,
		"home":       input.Home,
		"end":        input.End,
		"pageup":     input.PageUp,
		"pagedown":   input.PageDown,
		"insert":     input.Insert,
		"arrowup":    input.ArrowUp,
		"arrowdown":  input.ArrowDown,
		"arrowleft":  input.ArrowLeft,
		"arrowright": input.ArrowRight,
		"up":         input.ArrowUp,
		"down":       input.ArrowDown,
		"left":       input.ArrowLeft,
		"right":      input.ArrowRight,
	}[strings.ToLower(name)]
	return key, ok
}

func typeElement(el *rod.Element, text string) error {
	return el.Input(text)
}

func fillElement(el *rod.Element, value string) error {
	_, err := el.Eval(`function(value) {
		this.focus();
		this.value = value;
		this.dispatchEvent(new Event('input', {bubbles: true}));
		this.dispatchEvent(new Event('change', {bubbles: true}));
	}`, value)
	return err
}

func pressElement(el *rod.Element, spec string) error {
	mods, main, err := parseKeyCombo(spec)
	if err != nil {
		return err
	}
	actions, err := el.KeyActions()
	if err != nil {
		return err
	}
	return actions.Press(mods...).Type(main).Do()
}

var _ workflow.Page = (*Page)(nil)
