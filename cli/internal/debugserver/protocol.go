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

package debugserver

import "encoding/json"

// The messages exchanged between the debug server and its clients. They are
// shared by the server and `bal debug-tui`, and follow DAP naming.

const (
	// Path is the WebSocket endpoint of the debug server.
	Path = "/tui"
	// DefaultAddr is used when BAL_DEBUG_ADDR is not set.
	DefaultAddr = "127.0.0.1:9005"
)

// Message types.
const (
	TypeResponse = "response"
	TypeEvent    = "event"
)

// Request commands.
const (
	CommandSetBreakpoint = "setBreakpoint"
	CommandContinue      = "continue"
	CommandTerminate     = "terminate"
)

// Event names.
const (
	EventStopped    = "stopped"
	EventContinued  = "continued"
	EventTerminated = "terminated"
)

// Reasons carried by stopped and terminated events.
const (
	ReasonEntry              = "entry"
	ReasonBreakpoint         = "breakpoint"
	ReasonProgramExited      = "programExited"
	ReasonDebuggerTerminated = "debuggerTerminated"
)

// Request is sent by the client.
type Request struct {
	Seq       int             `json:"seq"`
	Command   string          `json:"command"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// SetBreakpointArgs are the arguments of CommandSetBreakpoint. Line is 1-based.
type SetBreakpointArgs struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// Response answers one Request.
type Response struct {
	Type       string `json:"type"`
	RequestSeq int    `json:"request_seq"`
	Command    string `json:"command"`
	Success    bool   `json:"success"`
	Message    string `json:"message,omitempty"`
}

// Event is sent by the server without a request.
type Event struct {
	Type  string `json:"type"`
	Event string `json:"event"`
	Body  any    `json:"body,omitempty"`
}

func NewEvent(name string, body any) Event {
	return Event{Type: TypeEvent, Event: name, Body: body}
}

// StoppedBody is the body of EventStopped. Only Reason is set for ReasonEntry.
type StoppedBody struct {
	Reason   string `json:"reason"`
	ThreadID uint64 `json:"threadId,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Function string `json:"function,omitempty"`
}

// TerminatedBody is the body of EventTerminated.
type TerminatedBody struct {
	Reason string `json:"reason"`
}

// ServerMessage decodes any message from the server, a Response or an Event,
// on the client side. Type says which fields are set.
type ServerMessage struct {
	Type string `json:"type"`

	// Response fields.
	RequestSeq int    `json:"request_seq"`
	Command    string `json:"command"`
	Success    bool   `json:"success"`
	Message    string `json:"message"`

	// Event fields.
	Event string          `json:"event"`
	Body  json.RawMessage `json:"body"`
}
