// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/network
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// BlockURLs blocks requests matching the given CDP URL patterns. An empty
// pattern list clears blocked URLs.
func (p *Page) BlockURLs(ctx context.Context, patterns []string) error {
	pageCtx, cancel := operationContext(ctx)
	defer cancel()
	if err := (&proto.NetworkEnable{}).Call(p.page.Context(pageCtx)); err != nil {
		return p.operationError(pageCtx, err)
	}
	if err := (&proto.NetworkSetBlockedURLs{Urls: patterns}).Call(p.page.Context(pageCtx)); err != nil {
		return p.operationError(pageCtx, err)
	}
	return nil
}

// ObserveNetwork registers a read-only observer for request, response, and
// finished events. The returned stop function cancels the observer; callers
// must call it when observation is no longer needed.
func (p *Page) ObserveNetwork(ctx context.Context, handler workflow.NetworkHandler) (func(), error) {
	if handler == nil {
		return nil, fmt.Errorf("%w: network handler is required", ErrInvalidInput)
	}
	if p.closed.Load() {
		return nil, ErrClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	observeCtx, cancel := context.WithCancel(ctx)
	requests := make(map[proto.NetworkRequestID]*workflow.NetworkRequest)
	responses := make(map[proto.NetworkRequestID]*workflow.NetworkResponse)

	wait := p.page.Context(observeCtx).EachEvent(
		func(e *proto.NetworkRequestWillBeSent) {
			if e.Request == nil {
				return
			}
			req := &workflow.NetworkRequest{
				ID:           string(e.RequestID),
				URL:          e.Request.URL,
				Method:       e.Request.Method,
				ResourceType: string(e.Type),
				Headers:      networkHeaders(e.Request.Headers),
				Body:         []byte(e.Request.PostData),
			}
			requests[e.RequestID] = req
			handler(workflow.NetworkEvent{Type: workflow.NetworkEventRequest, Request: req})
		},
		func(e *proto.NetworkResponseReceived) {
			if e.Response == nil {
				return
			}
			resp := &workflow.NetworkResponse{
				ID:         string(e.RequestID),
				URL:        e.Response.URL,
				Status:     e.Response.Status,
				StatusText: e.Response.StatusText,
				Headers:    networkHeaders(e.Response.Headers),
				MIMEType:   e.Response.MIMEType,
			}
			responses[e.RequestID] = resp
			handler(workflow.NetworkEvent{
				Type:     workflow.NetworkEventResponse,
				Request:  requests[e.RequestID],
				Response: resp,
			})
		},
		func(e *proto.NetworkLoadingFinished) {
			req := requests[e.RequestID]
			resp := responses[e.RequestID]
			if req != nil && resp != nil && (req.ResourceType == "XHR" || req.ResourceType == "Fetch") {
				body, err := (&proto.NetworkGetResponseBody{RequestID: e.RequestID}).Call(p.page.Context(observeCtx))
				if err != nil {
					resp.BodyError = err.Error()
				} else if body.Base64Encoded {
					if decoded, err := base64.StdEncoding.DecodeString(body.Body); err == nil {
						resp.Body = decoded
					} else {
						resp.BodyError = err.Error()
					}
				} else {
					resp.Body = []byte(body.Body)
				}
			}
			handler(workflow.NetworkEvent{
				Type:     workflow.NetworkEventFinished,
				Request:  req,
				Response: resp,
			})
			delete(requests, e.RequestID)
			delete(responses, e.RequestID)
		},
	)
	go wait()
	var once sync.Once
	stop := func() {
		once.Do(cancel)
	}
	p.addCleanup(stop)
	return stop, nil
}

// InterceptRequests intercepts requests matching pattern and invokes
// interceptor for each one. interceptor may continue, abort, or fulfill a
// request. The returned stop function disables interception.
func (p *Page) InterceptRequests(
	ctx context.Context,
	pattern string,
	interceptor workflow.NetworkInterceptor,
) (func(), error) {
	if interceptor == nil {
		return nil, fmt.Errorf("%w: network interceptor is required", ErrInvalidInput)
	}
	if p.closed.Load() {
		return nil, ErrClosed
	}
	if pattern == "" {
		pattern = "*"
	}
	router := p.page.HijackRequests()
	if err := router.Add(pattern, "", func(h *rod.Hijack) {
		req := workflow.NetworkRequest{
			URL:          h.Request.URL().String(),
			Method:       h.Request.Method(),
			ResourceType: string(h.Request.Type()),
			Headers:      networkHeaders(h.Request.Headers()),
			Body:         []byte(h.Request.Body()),
		}
		handlerCtx := h.Request.Req().Context()
		if handlerCtx == nil {
			handlerCtx = context.Background()
		}
		decision, err := interceptor(handlerCtx, req)
		if err != nil {
			h.Response.Fail(proto.NetworkErrorReasonAborted)
			return
		}
		switch decision.Action {
		case workflow.NetworkAbort:
			reason := decision.FailReason
			if reason == "" {
				reason = string(proto.NetworkErrorReasonAborted)
			}
			h.Response.Fail(proto.NetworkErrorReason(reason))
		case workflow.NetworkFulfill:
			if decision.Response == nil {
				h.Response.Fail(proto.NetworkErrorReasonAborted)
				return
			}
			status := decision.Response.Status
			if status == 0 {
				status = 200
			}
			h.Response.Payload().ResponseCode = status
			for key, value := range decision.Response.Headers {
				h.Response.SetHeader(key, value)
			}
			h.Response.SetBody(decision.Response.Body)
		default:
			cq := &proto.FetchContinueRequest{}
			if decision.Request != nil {
				if decision.Request.URL != "" {
					cq.URL = decision.Request.URL
				}
				if decision.Request.Method != "" {
					cq.Method = decision.Request.Method
				}
				if len(decision.Request.Body) > 0 {
					cq.PostData = decision.Request.Body
				}
				if len(decision.Request.Headers) > 0 {
					headers := make([]*proto.FetchHeaderEntry, 0, len(decision.Request.Headers))
					for key, value := range decision.Request.Headers {
						headers = append(headers, &proto.FetchHeaderEntry{Name: key, Value: value})
					}
					cq.Headers = headers
				}
			}
			h.ContinueRequest(cq)
		}
	}); err != nil {
		_ = router.Stop()
		return nil, fmt.Errorf("browser: add network interceptor: %w", err)
	}
	go router.Run()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			_ = router.Stop()
		})
	}
	p.addCleanup(stop)
	return stop, nil
}

func networkHeaders(headers proto.NetworkHeaders) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		out[strings.ToLower(key)] = value.Str()
	}
	return out
}
