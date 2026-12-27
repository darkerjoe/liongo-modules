// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/reference/workflow
// +----------------------------------------------------------------------
// Package reference provides a small reference Workflow for the browser
// Workflow SPI. It is an example implementation, not a platform publishing
// workflow. It depends only on the workflow SPI and the standard library.
package reference

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

// Workflow navigates to a URL and reports its URL and title.
type Workflow struct{}

// New returns the reference workflow.
func New() workflow.Workflow { return Workflow{} }

func (Workflow) Name() string                { return "reference.page-info" }
func (Workflow) Version() string             { return "0.1.0" }
func (Workflow) Maturity() workflow.Maturity { return workflow.MaturityExperimental }
func (Workflow) Description() string {
	return "Navigate to a URL and report its URL and title (reference SPI implementation)"
}

func (Workflow) Risk() workflow.Risk {
	return workflow.Risk{
		Level:        workflow.RiskMedium,
		Capabilities: []string{"browser", "network"},
		Description:  "opens an http/https URL in the browser and reads the page title",
	}
}

func (Workflow) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"required": ["url"],
		"properties": {
			"url": {"type": "string", "minLength": 1},
			"wait_selector": {"type": "string", "minLength": 1},
			"wait_timeout_ms": {"type": "integer", "minimum": 0}
		}
	}`)
}

type input struct {
	URL           string `json:"url"`
	WaitSelector  string `json:"wait_selector"`
	WaitTimeoutMS int    `json:"wait_timeout_ms"`
}

func (Workflow) Run(ctx context.Context, env workflow.Environment, raw json.RawMessage) (workflow.Result, error) {
	var in input
	if err := json.Unmarshal(raw, &in); err != nil {
		return failed("invalid input"), nil
	}
	parsedURL, err := url.Parse(in.URL)
	if err != nil || parsedURL.Host == "" || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return failed("url must be an http or https URL"), nil
	}
	browser := env.Browser()
	if browser == nil {
		return failed("browser capability is unavailable"), nil
	}
	page, err := browser.NewPage(ctx)
	if err != nil {
		return failed("open page failed"), nil
	}
	defer page.Close()

	if err := page.Navigate(ctx, in.URL); err != nil {
		return failed("navigation failed"), nil
	}
	if in.WaitSelector != "" {
		timeout := time.Duration(in.WaitTimeoutMS) * time.Millisecond
		if err := page.WaitVisible(ctx, in.WaitSelector, timeout); err != nil {
			return failed("waiting for selector failed"), nil
		}
	}

	titleValue, err := page.Eval(ctx, "document.title")
	if err != nil {
		return failed("reading page title failed"), nil
	}
	title, _ := titleValue.(string)
	output, err := json.Marshal(struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}{
		URL:   page.URL(),
		Title: title,
	})
	if err != nil {
		return failed("encoding output failed"), nil
	}
	return workflow.Result{
		Status: workflow.StatusSucceeded,
		Output: output,
	}, nil
}

func failed(reason string) workflow.Result {
	return workflow.Result{Status: workflow.StatusFailed, Error: reason}
}
