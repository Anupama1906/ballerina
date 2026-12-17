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

// Command debug-tui is a terminal client for the debug server of a Ballerina
// executable built with `bal build` and started with BAL_DEBUG=true. It needs
// neither bal nor balrt: it only speaks JSON over the WebSocket.
//
// Usage:
//
//	debug-tui [-addr 127.0.0.1:9005]
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/gorilla/websocket"
)

const (
	defaultAddr = "127.0.0.1:9005"
	path        = "/tui"

	prompt = "(bal-dbg) "
	help   = `commands:
  break <file>:<line>   (b)  set a breakpoint, e.g. b main.bal:6
  continue              (c)  start, or resume the stopped strands
  terminate             (q)  end the debug session; the program keeps running
  help                  (h)  show this help`
)

// The wire format of the debug server (cli/internal/debugserver). This tool
// keeps its own copy on purpose: like any other client, it depends only on
// the JSON, not on the server's Go code.

type request struct {
	Seq       int             `json:"seq"`
	Command   string          `json:"command"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type setBreakpointArgs struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// serverMessage decodes any message from the server: a response or an event.
type serverMessage struct {
	Type string `json:"type"` // "response" or "event"

	// Response fields.
	RequestSeq int    `json:"request_seq"`
	Command    string `json:"command"`
	Success    bool   `json:"success"`
	Message    string `json:"message"`

	// Event fields.
	Event string          `json:"event"`
	Body  json.RawMessage `json:"body"`
}

type stoppedBody struct {
	Reason   string `json:"reason"` // "entry" or "breakpoint"
	ThreadID uint64 `json:"threadId"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
}

type terminatedBody struct {
	Reason string `json:"reason"` // "programExited" or "debuggerTerminated"
}

func main() {
	addr := flag.String("addr", defaultAddr, "address of the debug server (BAL_DEBUG_ADDR of the program)")
	flag.Parse()
	if err := run(*addr, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "debug-tui:", err)
		os.Exit(1)
	}
}

func run(addr string, in io.Reader, out io.Writer) error {
	url := "ws://" + addr + path
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", url, err)
	}
	defer conn.Close()
	fmt.Fprintf(out, "connected to %s\n", url)

	// Print messages from the server until it terminates the session.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var msg serverMessage
			if err := conn.ReadJSON(&msg); err != nil {
				fmt.Fprintln(out, "■ connection closed")
				return
			}
			text, showPrompt := formatMessage(msg)
			if text != "" {
				fmt.Fprintln(out, text)
			}
			if msg.Type == "event" && msg.Event == "terminated" {
				return
			}
			if showPrompt {
				fmt.Fprint(out, prompt)
			}
		}
	}()

	// Read commands on another goroutine, so the loop below can also stop
	// when the server ends the session.
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(in)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	seq := 0
	for {
		select {
		case <-done:
			return nil
		case line, ok := <-lines:
			if !ok {
				return nil // end of input
			}
			line = strings.TrimSpace(line)
			switch line {
			case "":
				fmt.Fprint(out, prompt)
				continue
			case "help", "h":
				fmt.Fprintln(out, help)
				fmt.Fprint(out, prompt)
				continue
			}
			req, err := parseCommand(line)
			if err != nil {
				fmt.Fprintln(out, "✗", err)
				fmt.Fprint(out, prompt)
				continue
			}
			seq++
			req.Seq = seq
			if err := conn.WriteJSON(req); err != nil {
				return fmt.Errorf("sending %s: %w", req.Command, err)
			}
		}
	}
}

// parseCommand turns a line typed by the user into a request. The caller
// sets Seq.
func parseCommand(line string) (request, error) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return request{}, errors.New("empty command")
	}
	switch fields[0] {
	case "break", "b":
		usage := errors.New("usage: break <file>:<line>, e.g. b main.bal:6")
		if len(fields) != 2 {
			return request{}, usage
		}
		i := strings.LastIndex(fields[1], ":")
		if i <= 0 {
			return request{}, usage
		}
		n, err := strconv.Atoi(fields[1][i+1:])
		if err != nil || n < 1 {
			return request{}, usage
		}
		args, err := json.Marshal(setBreakpointArgs{File: fields[1][:i], Line: n})
		if err != nil {
			return request{}, err
		}
		return request{Command: "setBreakpoint", Arguments: args}, nil
	case "continue", "c":
		return request{Command: "continue"}, nil
	case "terminate", "q":
		return request{Command: "terminate"}, nil
	default:
		return request{}, fmt.Errorf("unknown command %q; type 'help'", fields[0])
	}
}

// formatMessage returns the line to print for a server message, and whether
// to show the prompt after it: only when the user is expected to type, so the
// prompt does not mix with output from a running program.
func formatMessage(msg serverMessage) (text string, showPrompt bool) {
	switch msg.Type {
	case "response":
		if !msg.Success {
			return fmt.Sprintf("✗ %s: %s", msg.Command, msg.Message), true
		}
		if msg.Command == "setBreakpoint" {
			return "✓ breakpoint set", true
		}
		return "", false // continue/terminate are reported by their events
	case "event":
		switch msg.Event {
		case "stopped":
			var body stoppedBody
			_ = json.Unmarshal(msg.Body, &body)
			if body.Reason == "entry" {
				return "⏸ paused at program entry; set breakpoints, then 'continue'", true
			}
			return fmt.Sprintf("⏸ strand %d stopped at %s:%d in %s", body.ThreadID, body.File, body.Line, body.Function), true
		case "continued":
			return "▶ running", false
		case "terminated":
			var body terminatedBody
			_ = json.Unmarshal(msg.Body, &body)
			if body.Reason == "debuggerTerminated" {
				return "■ debugger terminated; the program continues without breakpoints", false
			}
			return "■ program exited", false
		}
	}
	return fmt.Sprintf("? unexpected message: type=%q event=%q", msg.Type, msg.Event), true
}
