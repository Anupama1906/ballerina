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
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		line    string
		want    string // the request as JSON, without seq
		wantErr bool
	}{
		{line: "b loop.bal:6", want: `{"seq":0,"command":"setBreakpoint","arguments":{"file":"loop.bal","line":6}}`},
		{line: "break modules/x/main.bal:12", want: `{"seq":0,"command":"setBreakpoint","arguments":{"file":"modules/x/main.bal","line":12}}`},
		{line: "  b   loop.bal:6  ", want: `{"seq":0,"command":"setBreakpoint","arguments":{"file":"loop.bal","line":6}}`},
		{line: "c", want: `{"seq":0,"command":"continue"}`},
		{line: "continue", want: `{"seq":0,"command":"continue"}`},
		{line: "q", want: `{"seq":0,"command":"terminate"}`},
		{line: "terminate", want: `{"seq":0,"command":"terminate"}`},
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
			req, err := parseCommand(tt.line)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseCommand(%q) = %+v, want an error", tt.line, req)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCommand(%q) error: %v", tt.line, err)
			}
			got, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("parseCommand(%q) sends %s, want %s", tt.line, got, tt.want)
			}
		})
	}
}

// The messages below are written exactly as the debug server sends them.
func TestFormatMessage(t *testing.T) {
	tests := []struct {
		name       string
		received   string
		wantText   string
		wantPrompt bool
	}{
		{
			name:       "entry",
			received:   `{"type":"event","event":"stopped","body":{"reason":"entry"}}`,
			wantText:   "⏸ paused at program entry; set breakpoints, then 'continue'",
			wantPrompt: true,
		},
		{
			name:       "breakpoint",
			received:   `{"type":"event","event":"stopped","body":{"reason":"breakpoint","threadId":15,"file":"loop.bal","line":6,"function":"$anon/loop:main"}}`,
			wantText:   "⏸ strand 15 stopped at loop.bal:6 in $anon/loop:main",
			wantPrompt: true,
		},
		{
			name:     "continued",
			received: `{"type":"event","event":"continued"}`,
			wantText: "▶ running",
		},
		{
			name:     "program exited",
			received: `{"type":"event","event":"terminated","body":{"reason":"programExited"}}`,
			wantText: "■ program exited",
		},
		{
			name:     "debugger terminated",
			received: `{"type":"event","event":"terminated","body":{"reason":"debuggerTerminated"}}`,
			wantText: "■ debugger terminated; the program continues without breakpoints",
		},
		{
			name:       "breakpoint set",
			received:   `{"type":"response","request_seq":1,"command":"setBreakpoint","success":true}`,
			wantText:   "✓ breakpoint set",
			wantPrompt: true,
		},
		{
			name:       "failed request",
			received:   `{"type":"response","request_seq":2,"command":"setBreakpoint","success":false,"message":"bad line"}`,
			wantText:   "✗ setBreakpoint: bad line",
			wantPrompt: true,
		},
		{
			name:     "continue accepted",
			received: `{"type":"response","request_seq":3,"command":"continue","success":true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var msg serverMessage
			if err := json.Unmarshal([]byte(tt.received), &msg); err != nil {
				t.Fatal(err)
			}
			text, prompt := formatMessage(msg)
			if text != tt.wantText || prompt != tt.wantPrompt {
				t.Errorf("formatMessage(%s) = (%q, %v), want (%q, %v)", tt.received, text, prompt, tt.wantText, tt.wantPrompt)
			}
		})
	}
}
