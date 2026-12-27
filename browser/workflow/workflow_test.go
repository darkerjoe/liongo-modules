// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/workflow/workflow_test
// +----------------------------------------------------------------------
package workflow_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

type testWorkflow struct {
	name        string
	version     string
	description string
	maturity    workflow.Maturity
	risk        workflow.Risk
	schema      json.RawMessage
}

func validWorkflow() testWorkflow {
	return testWorkflow{
		name:        "douyin.publish",
		version:     "0.1.0",
		description: "publish a video to Douyin",
		maturity:    workflow.MaturityExperimental,
		risk: workflow.Risk{
			Level:        workflow.RiskMedium,
			Capabilities: []string{"browser", "publish"},
			Description:  "publishes content through a browser session",
		},
		schema: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}}}`),
	}
}

func (w testWorkflow) Name() string                 { return w.name }
func (w testWorkflow) Version() string              { return w.version }
func (w testWorkflow) Description() string          { return w.description }
func (w testWorkflow) Maturity() workflow.Maturity  { return w.maturity }
func (w testWorkflow) Risk() workflow.Risk          { return w.risk }
func (w testWorkflow) InputSchema() json.RawMessage { return w.schema }
func (w testWorkflow) Run(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
	return workflow.Result{Status: workflow.StatusSucceeded}, nil
}

func TestRegistryRegisterGetList(t *testing.T) {
	var registry workflow.Registry
	first := validWorkflow()
	second := validWorkflow()
	second.name = "xiaohongshu.publish"

	if err := registry.Register(first); err != nil {
		t.Fatalf("register first: %v", err)
	}
	if err := registry.Register(second); err != nil {
		t.Fatalf("register second: %v", err)
	}

	got, ok := registry.Get("douyin.publish")
	if !ok {
		t.Fatal("Get returned ok=false for a registered workflow")
	}
	if got.Name() != first.name {
		t.Fatalf("Get returned %q, want %q", got.Name(), first.name)
	}
	if _, ok := registry.Get("missing.workflow"); ok {
		t.Fatal("Get returned ok=true for an unknown workflow")
	}

	list := registry.List()
	if len(list) != 2 {
		t.Fatalf("List returned %d workflows, want 2", len(list))
	}
	if list[0].Name() != "douyin.publish" || list[1].Name() != "xiaohongshu.publish" {
		t.Fatalf("List is not sorted by name: %q, %q", list[0].Name(), list[1].Name())
	}
}

func TestRegistryRejectsDuplicateName(t *testing.T) {
	registry := workflow.NewRegistry()
	if err := registry.Register(validWorkflow()); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registry.Register(validWorkflow()); err == nil {
		t.Fatal("registering a duplicate name succeeded, want error")
	}
}

func TestRegistryRejectsInvalidMetadata(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*testWorkflow)
	}{
		{"empty name", func(w *testWorkflow) { w.name = "" }},
		{"name with whitespace", func(w *testWorkflow) { w.name = "douyin publish" }},
		{"invalid version", func(w *testWorkflow) { w.version = "1.0" }},
		{"empty description", func(w *testWorkflow) { w.description = " " }},
		{"invalid maturity", func(w *testWorkflow) { w.maturity = "beta" }},
		{"invalid risk level", func(w *testWorkflow) { w.risk.Level = "critical" }},
		{"empty risk description", func(w *testWorkflow) { w.risk.Description = "" }},
		{"empty capabilities", func(w *testWorkflow) { w.risk.Capabilities = nil }},
		{"empty capability", func(w *testWorkflow) { w.risk.Capabilities = []string{""} }},
		{"invalid schema", func(w *testWorkflow) { w.schema = json.RawMessage("{") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := validWorkflow()
			tc.mutate(&w)
			if err := workflow.NewRegistry().Register(w); err == nil {
				t.Fatal("Register succeeded, want validation error")
			}
		})
	}
}

func TestRegistryRejectsNilWorkflow(t *testing.T) {
	var w *testWorkflow
	if err := workflow.NewRegistry().Register(w); err == nil {
		t.Fatal("Register accepted a typed nil workflow")
	}
}

func TestSemverValidation(t *testing.T) {
	tests := []struct {
		version string
		valid   bool
	}{
		{"0.1.0", true},
		{"1.2.3", true},
		{"1.2.3-alpha.1", true},
		{"1.2.3+build.7", true},
		{"1.2.3-rc.1+exp.sha.5114f85", true},
		{"1.2", false},
		{"01.2.3", false},
		{"1.2.3-", false},
		{"1.2.3-01", false},
		{"1.2.3-a_b", false},
		{"1.2.3+a_b", false},
		{"1.2.3-a..b", false},
		{"1.2.3+a..b", false},
		{"v1.2.3", false},
		{"1.2.3+", false},
	}
	for _, tc := range tests {
		w := validWorkflow()
		w.version = tc.version
		err := workflow.NewRegistry().Register(w)
		if tc.valid && err != nil {
			t.Errorf("version %q rejected: %v", tc.version, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("version %q accepted, want rejection", tc.version)
		}
	}
}
