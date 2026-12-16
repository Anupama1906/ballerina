// Copyright (c) 2026, WSO2 LLC. (http://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package main

import (
	"encoding/json"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/cli/internal/debugserver"
)

func TestParseTUICommand(t *testing.T) {
	tests := []struct {
		line    string
		command string
		args    *debugserver.SetBreakpointArgs
		wantErr bool
	}{
		{line: "b loop.bal:6", command: debugserver.CommandSetBreakpoint, args: &debugserver.SetBreakpointArgs{File: "loop.bal", Line: 6}},
		{line: "break modules/x/main.bal:12", command: debugserver.CommandSetBreakpoint, args: &debugserver.SetBreakpointArgs{File: "modules/x/main.bal", Line: 12}},
		{line: "  b   loop.bal:6  ", command: debugserver.CommandSetBreakpoint, args: &debugserver.SetBreakpointArgs{File: "loop.bal", Line: 6}},
		{line: "c", command: debugserver.CommandContinue},
		{line: "continue", command: debugserver.CommandContinue},
		{line: "q", command: debugserver.CommandTerminate},
		{line: "terminate", command: debugserver.CommandTerminate},
		{line: "b", wantErr: true},
		{line: "b loop.bal", wantErr: true},
		{line: "b loop.bal:x", wantErr: true},
		{line: "b loop.bal:0", wantErr: true},
		{line: "b :6", wantErr: true},
		{line: "b loop.bal:6 extra", wantErr: true},
		{line: "foo", wantErr: true},
		{line: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			req, err := parseTUICommand(tt.line)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseTUICommand(%q) = %+v, want an error", tt.line, req)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseTUICommand(%q) error: %v", tt.line, err)
			}
			if req.Command != tt.command {
				t.Errorf("command = %q, want %q", req.Command, tt.command)
			}
			if tt.args == nil {
				if req.Arguments != nil {
					t.Errorf("arguments = %s, want none", req.Arguments)
				}
				return
			}
			var got debugserver.SetBreakpointArgs
			if err := json.Unmarshal(req.Arguments, &got); err != nil {
				t.Fatalf("arguments %s: %v", req.Arguments, err)
			}
			if got != *tt.args {
				t.Errorf("arguments = %+v, want %+v", got, *tt.args)
			}
		})
	}
}

// TestFormatTUIMessage encodes messages the way the server does and decodes
// them the way the TUI does, so it also checks the two agree on the format.
func TestFormatTUIMessage(t *testing.T) {
	tests := []struct {
		name       string
		sent       any
		wantText   string
		wantPrompt bool
	}{
		{
			name:       "entry",
			sent:       debugserver.NewEvent(debugserver.EventStopped, debugserver.StoppedBody{Reason: debugserver.ReasonEntry}),
			wantText:   "⏸ paused at program entry; set breakpoints, then 'continue'",
			wantPrompt: true,
		},
		{
			name: "breakpoint",
			sent: debugserver.NewEvent(debugserver.EventStopped, debugserver.StoppedBody{
				Reason: debugserver.ReasonBreakpoint, ThreadID: 15, File: "loop.bal", Line: 6, Function: "$anon/loop:main",
			}),
			wantText:   "⏸ strand 15 stopped at loop.bal:6 in $anon/loop:main",
			wantPrompt: true,
		},
		{
			name:     "continued",
			sent:     debugserver.NewEvent(debugserver.EventContinued, nil),
			wantText: "▶ running",
		},
		{
			name:     "program exited",
			sent:     debugserver.NewEvent(debugserver.EventTerminated, debugserver.TerminatedBody{Reason: debugserver.ReasonProgramExited}),
			wantText: "■ program exited",
		},
		{
			name:     "debugger terminated",
			sent:     debugserver.NewEvent(debugserver.EventTerminated, debugserver.TerminatedBody{Reason: debugserver.ReasonDebuggerTerminated}),
			wantText: "■ debugger terminated; the program continues without breakpoints",
		},
		{
			name:       "breakpoint set",
			sent:       debugserver.Response{Type: debugserver.TypeResponse, RequestSeq: 1, Command: debugserver.CommandSetBreakpoint, Success: true},
			wantText:   "✓ breakpoint set",
			wantPrompt: true,
		},
		{
			name: "failed request",
			sent: debugserver.Response{
				Type: debugserver.TypeResponse, RequestSeq: 2, Command: debugserver.CommandSetBreakpoint, Message: "bad line",
			},
			wantText:   "✗ setBreakpoint: bad line",
			wantPrompt: true,
		},
		{
			name: "continue accepted",
			sent: debugserver.Response{Type: debugserver.TypeResponse, RequestSeq: 3, Command: debugserver.CommandContinue, Success: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.sent)
			if err != nil {
				t.Fatal(err)
			}
			var msg debugserver.ServerMessage
			if err := json.Unmarshal(data, &msg); err != nil {
				t.Fatal(err)
			}
			text, prompt := formatTUIMessage(msg)
			if text != tt.wantText || prompt != tt.wantPrompt {
				t.Errorf("formatTUIMessage(%s) = (%q, %v), want (%q, %v)", data, text, prompt, tt.wantText, tt.wantPrompt)
			}
		})
	}
}
